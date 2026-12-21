// Package objects is Tidepool's file storage: buckets of files kept on disk
// under <dir>/objects/<ref>/<bucket>/<path>, and resized image renders cached
// under <dir>/cache/images.
package objects

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.laravel.com/model"

	"app/access"
	"app/models"
	"app/tursodb"
)

var (
	ErrTooLarge = errors.New("the file is larger than the bucket allows")
	ErrMimeType = errors.New("the bucket does not allow this type of file")

	bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
)

// Store keeps buckets' files on disk.
type Store struct {
	root   string
	images *imageCache
}

// NewStore keeps objects under dir/objects and image renders under
// dir/cache/images, evicting renders once they take more than cacheBytes.
func NewStore(dir string, cacheBytes int64) *Store {
	return &Store{
		root:   filepath.Join(dir, "objects"),
		images: newImageCache(filepath.Join(dir, "cache", "images"), cacheBytes),
	}
}

// Object is a stored file.
type Object struct {
	Bucket      string    `json:"bucket"`
	Name        string    `json:"name"`
	Size        int64     `json:"size"`
	ContentType string    `json:"content_type"`
	ETag        string    `json:"etag"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// BucketInput creates or changes a bucket. Nil fields keep their value.
type BucketInput struct {
	Name             string    `json:"name"`
	Public           *bool     `json:"public"`
	FileSizeLimit    *int64    `json:"file_size_limit"`
	AllowedMimeTypes *[]string `json:"allowed_mime_types"`
}

// CanRead reports whether the caller may read a bucket's objects: anyone for
// a public bucket, otherwise a key with data:read that isn't the publishable
// anon key (which ships in browsers, so it can't guard private files).
func CanRead(p *access.Principal, b models.Bucket) bool {
	return b.Public || (p != nil && hasKey(p) && p.Can(models.ScopeDataRead) && p.Role() != models.RoleAnon)
}

// CanWrite reports whether the caller may change a bucket's objects.
func CanWrite(p *access.Principal) bool {
	return p != nil && hasKey(p) && p.Can(models.ScopeDataWrite)
}

func hasKey(p *access.Principal) bool {
	return p.User != nil || p.Token != nil || p.EndUser != nil
}

// Buckets lists a project's buckets by name.
func (s *Store) Buckets(ctx context.Context, project *models.Project) ([]models.Bucket, error) {
	return model.Query[models.Bucket]().WhereEq("project_id", project.ID).OrderBy("name").Get(ctx)
}

// Bucket finds a project's bucket by name.
func (s *Store) Bucket(ctx context.Context, project *models.Project, name string) (models.Bucket, error) {
	b, err := model.Query[models.Bucket]().WhereEq("project_id", project.ID).WhereEq("name", name).First(ctx)
	if err != nil {
		return b, fmt.Errorf("%w: bucket %q", tursodb.ErrNotFound, name)
	}
	return b, nil
}

func (s *Store) CreateBucket(ctx context.Context, project *models.Project, in BucketInput) (models.Bucket, error) {
	if !bucketName.MatchString(in.Name) {
		return models.Bucket{}, fmt.Errorf("%w: a bucket name must be 1-63 lowercase letters, digits, dashes or underscores", tursodb.ErrInvalid)
	}
	if _, err := s.Bucket(ctx, project, in.Name); err == nil {
		return models.Bucket{}, fmt.Errorf("%w: bucket %q already exists", tursodb.ErrInvalid, in.Name)
	}

	b := models.Bucket{ProjectID: project.ID, Name: in.Name}
	b.AllowedMimeTypes.V = []string{}
	if err := apply(&b, in); err != nil {
		return models.Bucket{}, err
	}
	if err := model.Create(ctx, &b); err != nil {
		return models.Bucket{}, err
	}
	return b, nil
}

func (s *Store) UpdateBucket(ctx context.Context, project *models.Project, name string, in BucketInput) (models.Bucket, error) {
	b, err := s.Bucket(ctx, project, name)
	if err != nil {
		return b, err
	}
	if err := apply(&b, in); err != nil {
		return b, err
	}
	return b, model.Save(ctx, &b)
}

// DeleteBucket removes a bucket with all of its files and renders.
func (s *Store) DeleteBucket(ctx context.Context, project *models.Project, name string) error {
	b, err := s.Bucket(ctx, project, name)
	if err != nil {
		return err
	}
	if err := model.Delete(ctx, &b); err != nil {
		return err
	}
	s.images.forget(project.Ref, name)
	return os.RemoveAll(filepath.Join(s.root, project.Ref, name))
}

// RemoveProject deletes every file and render of a project.
func (s *Store) RemoveProject(ref string) error {
	if !filepath.IsLocal(ref) {
		return fmt.Errorf("%w: bad project ref", tursodb.ErrInvalid)
	}
	s.images.forget(ref)
	return os.RemoveAll(filepath.Join(s.root, ref))
}

// Put stores body at name in the bucket, replacing any existing file and its
// renders. contentType is what the client declared, if anything.
func (s *Store) Put(ctx context.Context, project *models.Project, b models.Bucket, name string, body io.Reader, contentType string) (Object, error) {
	dst, err := s.path(project.Ref, b.Name, name)
	if err != nil {
		return Object{}, err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return Object{}, err
	}

	tmp := dst + ".upload-" + randomHex(6)
	defer os.Remove(tmp)
	f, err := os.Create(tmp)
	if err != nil {
		return Object{}, err
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(body, head)
	head = head[:n]
	src := io.MultiReader(bytes.NewReader(head), body)
	if b.FileSizeLimit != nil {
		src = io.LimitReader(src, *b.FileSizeLimit+1)
	}
	written, err := io.Copy(f, src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return Object{}, err
	}
	if b.FileSizeLimit != nil && written > *b.FileSizeLimit {
		return Object{}, ErrTooLarge
	}

	typ := detectType(name, contentType, head)
	if !allowed(b.AllowedMimeTypes.V, typ) {
		return Object{}, fmt.Errorf("%w (%s; it allows %s)", ErrMimeType, typ, strings.Join(b.AllowedMimeTypes.V, ", "))
	}
	if err := os.Rename(tmp, dst); err != nil {
		return Object{}, err
	}
	s.images.forget(project.Ref, b.Name, name)
	return s.Stat(project.Ref, b.Name, name)
}

// Stat describes a stored file.
func (s *Store) Stat(ref, bucket, name string) (Object, error) {
	p, err := s.path(ref, bucket, name)
	if err != nil {
		return Object{}, err
	}
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() {
		return Object{}, fmt.Errorf("%w: object %s/%s", tursodb.ErrNotFound, bucket, name)
	}
	return describe(bucket, name, info, p), nil
}

// File returns the path on disk of a stored file, for serving it.
func (s *Store) File(ref, bucket, name string) (string, Object, error) {
	obj, err := s.Stat(ref, bucket, name)
	if err != nil {
		return "", obj, err
	}
	p, _ := s.path(ref, bucket, name)
	return p, obj, nil
}

// Remove deletes a stored file and its renders.
func (s *Store) Remove(ref, bucket, name string) error {
	p, err := s.path(ref, bucket, name)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: object %s/%s", tursodb.ErrNotFound, bucket, name)
		}
		return err
	}
	s.images.forget(ref, bucket, name)
	pruneEmpty(filepath.Dir(p), filepath.Join(s.root, ref, bucket))
	return nil
}

// MaxList is the most files List returns at once.
const MaxList = 1000

// List returns the files in a bucket whose names start with prefix, in name
// order: up to limit of them (at most MaxList) after skipping offset.
func (s *Store) List(ref, bucket, prefix string, limit, offset int) ([]Object, error) {
	if limit <= 0 || limit > MaxList {
		limit = MaxList
	}
	if !bucketName.MatchString(bucket) || !filepath.IsLocal(ref) {
		return nil, fmt.Errorf("%w: bad bucket", tursodb.ErrInvalid)
	}
	root := filepath.Join(s.root, ref, bucket)
	out := []Object{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return filepath.SkipAll
			}
			return err
		}
		if d.IsDir() || strings.Contains(d.Name(), ".upload-") {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		name := filepath.ToSlash(rel)
		if !strings.HasPrefix(name, prefix) {
			return nil
		}
		if offset > 0 {
			offset--
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		out = append(out, describe(bucket, name, info, p))
		if len(out) >= limit {
			return filepath.SkipAll
		}
		return nil
	})
	return out, err
}

// path resolves an object name to a file inside the bucket's directory,
// refusing names that would escape it.
func (s *Store) path(ref, bucket, name string) (string, error) {
	if !bucketName.MatchString(bucket) || !filepath.IsLocal(ref) {
		return "", fmt.Errorf("%w: bad bucket", tursodb.ErrInvalid)
	}
	if !validName(name) {
		return "", fmt.Errorf("%w: object names must be relative paths without empty, '.' or '..' segments", tursodb.ErrInvalid)
	}
	return filepath.Join(s.root, ref, bucket, filepath.FromSlash(name)), nil
}

func validName(name string) bool {
	if name == "" || len(name) > 1024 || strings.ContainsAny(name, "\x00\\") {
		return false
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.Contains(seg, ".upload-") {
			return false
		}
	}
	return filepath.IsLocal(filepath.FromSlash(name))
}

func apply(b *models.Bucket, in BucketInput) error {
	if in.Public != nil {
		b.Public = *in.Public
	}
	if in.FileSizeLimit != nil {
		if *in.FileSizeLimit < 0 {
			return fmt.Errorf("%w: file_size_limit must be positive", tursodb.ErrInvalid)
		}
		b.FileSizeLimit = in.FileSizeLimit
		if *in.FileSizeLimit == 0 {
			b.FileSizeLimit = nil
		}
	}
	if in.AllowedMimeTypes != nil {
		types := *in.AllowedMimeTypes
		for _, t := range types {
			if !strings.Contains(t, "/") {
				return fmt.Errorf("%w: %q is not a MIME type such as image/png or image/*", tursodb.ErrInvalid, t)
			}
		}
		if types == nil {
			types = []string{}
		}
		b.AllowedMimeTypes.V = types
	}
	return nil
}

func describe(bucket, name string, info fs.FileInfo, p string) Object {
	return Object{
		Bucket:      bucket,
		Name:        name,
		Size:        info.Size(),
		ContentType: typeOf(name, p),
		ETag:        fmt.Sprintf(`"%x-%x"`, info.ModTime().UnixNano(), info.Size()),
		UpdatedAt:   info.ModTime().UTC(),
	}
}

func typeOf(name, p string) string {
	if t := mime.TypeByExtension(path.Ext(name)); t != "" {
		return t
	}
	f, err := os.Open(p)
	if err != nil {
		return "application/octet-stream"
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	return http.DetectContentType(head[:n])
}

func detectType(name, declared string, head []byte) string {
	if t := mime.TypeByExtension(path.Ext(name)); t != "" {
		return baseType(t)
	}
	if declared != "" && declared != "application/octet-stream" && !strings.HasPrefix(declared, "multipart/") {
		return baseType(declared)
	}
	return baseType(http.DetectContentType(head))
}

func baseType(t string) string {
	if mt, _, err := mime.ParseMediaType(t); err == nil {
		return mt
	}
	return t
}

func allowed(types []string, typ string) bool {
	if len(types) == 0 {
		return true
	}
	return slices.ContainsFunc(types, func(t string) bool {
		if prefix, ok := strings.CutSuffix(t, "/*"); ok {
			return strings.HasPrefix(typ, prefix+"/")
		}
		return t == typ || t == "*/*" || t == "*"
	})
}

func pruneEmpty(dir, stop string) {
	for dir != stop && strings.HasPrefix(dir, stop) {
		if os.Remove(dir) != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Size is the bytes a project's stored files take on disk.
func (s *Store) Size(ref string) int64 {
	if !filepath.IsLocal(ref) {
		return 0
	}
	var total int64
	filepath.WalkDir(filepath.Join(s.root, ref), func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}
