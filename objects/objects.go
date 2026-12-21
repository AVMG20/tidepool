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
	"sync"
	"syscall"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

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
	locks  pathLocks

	// MaxUpload is the install's ceiling on a file's size, which no bucket
	// may raise.
	MaxUpload int64

	// BeforeUpload, when set, runs once an upload is received and before it
	// replaces anything; its error refuses the upload.
	BeforeUpload func(ctx context.Context, ref string, obj Object, actor tursodb.Actor) error

	// Changed, when set, hears of each stored ("on_upload") and deleted
	// ("on_delete") file once it is done.
	Changed func(ref, event string, obj Object, actor tursodb.Actor)
}

// NewStore keeps objects under dir/objects and image renders under
// dir/cache/images, evicting renders once they take more than cacheBytes.
func NewStore(dir string, cacheBytes int64) *Store {
	return &Store{
		root:      filepath.Join(dir, "objects"),
		images:    newImageCache(filepath.Join(dir, "cache", "images"), cacheBytes),
		MaxUpload: DefaultMaxUploadBytes,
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

// BucketInput creates or changes a bucket. Nil fields keep their value;
// Public true is the same as ReadAccess "public".
type BucketInput struct {
	Name                   string    `json:"name"`
	Public                 *bool     `json:"public"`
	ReadAccess             *string   `json:"read_access"`
	WriteAccess            *string   `json:"write_access"`
	FileSizeLimit          Limit     `json:"file_size_limit"`
	AllowedMimeTypes       *[]string `json:"allowed_mime_types"`
	UserUploadsPerMinute   Limit     `json:"user_uploads_per_minute"`
	BucketUploadsPerMinute Limit     `json:"bucket_uploads_per_minute"`
	MaxObjectsPerUser      Limit     `json:"max_objects_per_user"`
	MaxBytesPerUser        Limit     `json:"max_bytes_per_user"`
}

// Upload is a file to store. Actor is who sends it: end users are held to
// the bucket's per-user limits and recorded as the file's owner.
type Upload struct {
	Name        string
	Body        io.Reader
	ContentType string
	Actor       tursodb.Actor
}

// ValidBucketName reports whether name may name a bucket.
func ValidBucketName(name string) bool {
	return bucketName.MatchString(name)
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

	b := models.Bucket{ProjectID: project.ID, Name: in.Name, ReadAccess: models.AccessOwner, WriteAccess: models.AccessOwner}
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
	if _, err := model.Query[models.StorageObject]().WhereEq("bucket_id", b.ID).Delete(ctx); err != nil {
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

// Put stores an upload in the bucket, replacing any existing file and its
// renders, and records who uploaded it. End users are held to the bucket's
// per-user limits, and BeforeUpload may refuse the file.
func (s *Store) Put(ctx context.Context, project *models.Project, b models.Bucket, up Upload) (Object, error) {
	if _, err := s.path(project.Ref, b.Name, up.Name); err != nil {
		return Object{}, err
	}

	// From the limit check until the record is written, uploads and deletes
	// of the path take turns, so the record matches the file on disk, and so
	// do a user's uploads, so that together they stay within the limits. The
	// user's lock is named like no file can be.
	var prev *models.StorageObject
	unlockUser, unlock := func() {}, func() {}
	defer func() { unlock(); unlockUser() }()
	obj, err := s.write(project.Ref, b, up, func(incoming Object) error {
		if isEndUser(up.Actor) {
			unlockUser = s.locks.lock(project.Ref, b.Name, "/"+up.Actor.UserID)
		}
		unlock = s.locks.lock(project.Ref, b.Name, up.Name)
		if o, err := model.Query[models.StorageObject]().WhereEq("bucket_id", b.ID).WhereEq("name", up.Name).First(ctx); err == nil {
			prev = &o
		}
		if isEndUser(up.Actor) {
			if err := checkUserLimits(ctx, b, up.Actor.UserID, prev, incoming.Size); err != nil {
				return err
			}
		}
		if s.BeforeUpload != nil {
			return s.BeforeUpload(ctx, project.Ref, incoming, up.Actor)
		}
		return nil
	})
	if err != nil {
		return obj, err
	}
	if err := record(ctx, b, up, prev, obj.Size); err != nil {
		return obj, err
	}
	if s.Changed != nil {
		s.Changed(project.Ref, "on_upload", obj, up.Actor)
	}
	return obj, nil
}

// write stores an upload on disk once check accepts the received file.
func (s *Store) write(ref string, b models.Bucket, up Upload, check func(Object) error) (Object, error) {
	dst, err := s.path(ref, b.Name, up.Name)
	if err != nil {
		return Object{}, err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return Object{}, nameConflict(err, up.Name)
	}

	tmp := dst + ".upload-" + randomHex(6)
	defer os.Remove(tmp)
	f, err := os.Create(tmp)
	if err != nil {
		return Object{}, err
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(up.Body, head)
	head = head[:n]
	limit := s.MaxFileSize(b)
	written, err := io.Copy(f, io.LimitReader(io.MultiReader(bytes.NewReader(head), up.Body), limit+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return Object{}, err
	}
	if written > limit {
		return Object{}, fmt.Errorf("%w (%s at most)", ErrTooLarge, formatBytes(limit))
	}

	typ := detectType(up.Name, up.ContentType, head)
	if !allowed(b.AllowedMimeTypes.V, typ) {
		return Object{}, fmt.Errorf("%w (%s; it allows %s)", ErrMimeType, typ, strings.Join(b.AllowedMimeTypes.V, ", "))
	}
	if check != nil {
		if err := check(Object{Bucket: b.Name, Name: up.Name, Size: written, ContentType: typ}); err != nil {
			return Object{}, err
		}
	}
	if err := os.Rename(tmp, dst); err != nil {
		return Object{}, nameConflict(err, up.Name)
	}
	s.images.forget(ref, b.Name, up.Name)
	return s.Stat(ref, b.Name, up.Name)
}

// nameConflict explains why a file can't be stored where a folder is, or in
// a folder where a file is.
func nameConflict(err error, name string) error {
	if errors.Is(err, syscall.ENOTDIR) || errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%w: %q clashes with a stored file: a path can't be both a file and a folder", tursodb.ErrInvalid, name)
	}
	return err
}

// record keeps the stored file's size and its uploader: an end user who
// replaces a file takes it over, so it counts toward their limits.
func record(ctx context.Context, b models.Bucket, up Upload, prev *models.StorageObject, size int64) error {
	if prev != nil {
		values := db.Values{"size": size}
		if isEndUser(up.Actor) {
			values["owner_id"] = up.Actor.UserID
		}
		_, err := model.Query[models.StorageObject]().WhereEq("id", prev.ID).Update(ctx, values)
		return err
	}
	o := models.StorageObject{BucketID: b.ID, Name: up.Name, Size: size}
	if up.Actor.UserID != "" {
		o.OwnerID = &up.Actor.UserID
	}
	return model.Create(ctx, &o)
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

// Remove deletes a stored file, its renders and its record.
func (s *Store) Remove(ctx context.Context, project *models.Project, b models.Bucket, name string, actor tursodb.Actor) error {
	defer s.locks.lock(project.Ref, b.Name, name)()
	obj, err := s.Stat(project.Ref, b.Name, name)
	if err != nil {
		return err
	}
	p, _ := s.path(project.Ref, b.Name, name)
	if err := os.Remove(p); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: object %s/%s", tursodb.ErrNotFound, b.Name, name)
		}
		return err
	}
	s.images.forget(project.Ref, b.Name, name)
	pruneEmpty(filepath.Dir(p), filepath.Join(s.root, project.Ref, b.Name))
	if _, err := model.Query[models.StorageObject]().WhereEq("bucket_id", b.ID).WhereEq("name", name).Delete(ctx); err != nil {
		return err
	}
	if s.Changed != nil {
		s.Changed(project.Ref, "on_delete", obj, actor)
	}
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
	if err := applyAccess(b, in); err != nil {
		return err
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

func isEndUser(actor tursodb.Actor) bool {
	return actor.Role != models.RoleService && actor.UserID != ""
}

// pathLocks serializes the writes to each object path.
type pathLocks struct {
	mu   sync.Mutex
	held map[string]*pathLock
}

type pathLock struct {
	sync.Mutex
	users int
}

// lock waits for the path and returns the function that releases it.
func (l *pathLocks) lock(ref, bucket, name string) (unlock func()) {
	key := ref + "/" + bucket + "/" + name
	l.mu.Lock()
	if l.held == nil {
		l.held = map[string]*pathLock{}
	}
	pl := l.held[key]
	if pl == nil {
		pl = &pathLock{}
		l.held[key] = pl
	}
	pl.users++
	l.mu.Unlock()

	pl.Lock()
	return func() {
		pl.Unlock()
		l.mu.Lock()
		if pl.users--; pl.users == 0 {
			delete(l.held, key)
		}
		l.mu.Unlock()
	}
}
