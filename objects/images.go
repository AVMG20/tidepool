package objects

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gen2brain/webp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"golang.org/x/sync/singleflight"

	"app/tursodb"
)

const (
	maxSide   = 5000
	maxPixels = 50_000_000
)

var ErrNotImage = errors.New("only JPEG, PNG, GIF and WebP images can be transformed")

// Transform describes an image render. Zero width or height keeps the
// aspect ratio; Format defaults to the source's format.
type Transform struct {
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Format  string `json:"format"`  // webp, jpeg or png
	Quality int    `json:"quality"` // 1-100, default 80
	Fit     string `json:"fit"`     // cover (default), contain or fill
}

// Rendered is a cached render, ready to be served from Path.
type Rendered struct {
	Path        string
	ContentType string
	ETag        string
}

var formats = map[string]string{"webp": "image/webp", "jpeg": "image/jpeg", "png": "image/png"}

// Render returns the transformed image of a stored file, making it on the
// first request and serving it from the cache afterwards.
func (s *Store) Render(ctx context.Context, ref, bucket, name string, t Transform) (Rendered, error) {
	src, obj, err := s.File(ref, bucket, name)
	if err != nil {
		return Rendered{}, err
	}
	if t, err = t.normalize(obj.ContentType); err != nil {
		return Rendered{}, err
	}

	sum := sha256.Sum256([]byte(fmt.Sprintf("%d|%d|%s|%d|%s|%s", t.Width, t.Height, t.Format, t.Quality, t.Fit, obj.ETag)))
	variant := hex.EncodeToString(sum[:12])
	r := Rendered{
		Path:        filepath.Join(s.images.objectDir(ref, bucket, name), variant+"."+t.Format),
		ContentType: formats[t.Format],
		ETag:        `"` + variant + `"`,
	}
	if s.images.hit(r.Path) {
		return r, nil
	}

	_, err, _ = s.images.group.Do(r.Path, func() (any, error) {
		if s.images.hit(r.Path) {
			return nil, nil
		}
		data, err := render(src, t)
		if err != nil {
			return nil, err
		}
		return nil, s.images.store(r.Path, data)
	})
	return r, err
}

func (t Transform) normalize(sourceType string) (Transform, error) {
	if !slices.Contains([]string{"image/jpeg", "image/png", "image/gif", "image/webp"}, sourceType) {
		return t, ErrNotImage
	}
	if t.Width < 0 || t.Height < 0 || t.Width > maxSide || t.Height > maxSide {
		return t, fmt.Errorf("%w: width and height must be 0-%d", tursodb.ErrInvalid, maxSide)
	}
	if t.Quality == 0 {
		t.Quality = 80
	}
	if t.Quality < 1 || t.Quality > 100 {
		return t, fmt.Errorf("%w: quality must be 1-100", tursodb.ErrInvalid)
	}
	t.Fit = strings.ToLower(t.Fit)
	if t.Fit == "" {
		t.Fit = "cover"
	}
	if t.Fit != "cover" && t.Fit != "contain" && t.Fit != "fill" {
		return t, fmt.Errorf("%w: fit must be cover, contain or fill", tursodb.ErrInvalid)
	}
	t.Format = strings.ToLower(t.Format)
	if t.Format == "jpg" {
		t.Format = "jpeg"
	}
	if t.Format == "" {
		t.Format = strings.TrimPrefix(sourceType, "image/")
		if t.Format == "gif" {
			t.Format = "png"
		}
	}
	if formats[t.Format] == "" {
		return t, fmt.Errorf("%w: format must be webp, jpeg or png", tursodb.ErrInvalid)
	}
	return t, nil
}

// work keeps the number of images decoded at once, and so memory, low.
var work = make(chan struct{}, 2)

func render(src string, t Transform) ([]byte, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, ErrNotImage
	}
	if cfg.Width*cfg.Height > maxPixels {
		return nil, fmt.Errorf("%w: the image has too many pixels to transform", tursodb.ErrInvalid)
	}

	work <- struct{}{}
	defer func() { <-work }()

	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrNotImage
	}
	if format == "jpeg" {
		img = rotate(img, exifOrientation(data))
	}
	if img, err = resize(img, t); err != nil {
		return nil, err
	}

	var out bytes.Buffer
	switch t.Format {
	case "webp":
		err = webp.Encode(&out, img, webp.Options{Quality: t.Quality, Method: 4})
	case "jpeg":
		err = jpeg.Encode(&out, img, &jpeg.Options{Quality: t.Quality})
	default:
		err = png.Encode(&out, img)
	}
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", t.Format, err)
	}
	return out.Bytes(), nil
}

// resize scales img to the transform's box: cover fills the box and crops
// the overflow from the centre, contain fits inside it, fill stretches.
func resize(img image.Image, t Transform) (image.Image, error) {
	b := img.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())
	tw, th := float64(t.Width), float64(t.Height)
	src := b

	switch {
	case tw == 0 && th == 0:
		return img, nil
	case th == 0:
		th = h * tw / w
	case tw == 0:
		tw = w * th / h
	case t.Fit == "contain":
		scale := min(tw/w, th/h)
		tw, th = w*scale, h*scale
	case t.Fit == "cover":
		scale := max(tw/w, th/h)
		cw, ch := tw/scale, th/scale
		x0, y0 := b.Min.X+int((w-cw)/2), b.Min.Y+int((h-ch)/2)
		src = image.Rect(x0, y0, x0+max(1, int(cw+0.5)), y0+max(1, int(ch+0.5))).Intersect(b)
	}

	// Scaling needs memory for the result and for a buffer of the result's
	// width by the source's height.
	if tw > maxSide || th > maxSide || tw*float64(src.Dy()) > maxPixels {
		return nil, fmt.Errorf("%w: the resized image would be too large; ask for a smaller width or height", tursodb.ErrInvalid)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, max(1, int(tw+0.5)), max(1, int(th+0.5))))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, src, draw.Src, nil)
	return dst, nil
}

// imageCache is an LRU index over the render files on disk. It is rebuilt
// from the files' modification times on first use, and a hit touches its
// file so the order survives restarts.
type imageCache struct {
	dir   string
	limit int64
	group singleflight.Group

	load  sync.Once
	mu    sync.Mutex
	order *list.List // front is the most recently used
	files map[string]*list.Element
	size  int64
}

type cachedFile struct {
	path string
	size int64
}

func newImageCache(dir string, limit int64) *imageCache {
	return &imageCache{dir: dir, limit: limit, order: list.New(), files: map[string]*list.Element{}}
}

func (c *imageCache) objectDir(ref, bucket, name string) string {
	sum := sha256.Sum256([]byte(name))
	return filepath.Join(c.dir, ref, bucket, hex.EncodeToString(sum[:16]))
}

func (c *imageCache) hit(path string) bool {
	c.index()
	c.mu.Lock()
	el, ok := c.files[path]
	if ok {
		c.order.MoveToFront(el)
	}
	c.mu.Unlock()
	if !ok {
		return false
	}

	now := time.Now()
	if os.Chtimes(path, now, now) != nil {
		c.drop(path)
		return false
	}
	return true
}

func (c *imageCache) store(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp-" + randomHex(6)
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.add(path, int64(len(data)))
	c.evict(path)
	return nil
}

// forget removes the renders of an object (ref, bucket, name), a bucket
// (ref, bucket) or a whole project (ref).
func (c *imageCache) forget(parts ...string) {
	dir := filepath.Join(append([]string{c.dir}, parts...)...)
	if len(parts) == 3 {
		dir = c.objectDir(parts[0], parts[1], parts[2])
	}
	c.index()

	c.mu.Lock()
	for path, el := range c.files {
		if strings.HasPrefix(path, dir+string(filepath.Separator)) {
			c.order.Remove(el)
			delete(c.files, path)
			c.size -= el.Value.(cachedFile).size
		}
	}
	c.mu.Unlock()
	os.RemoveAll(dir)
}

func (c *imageCache) drop(path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.files[path]; ok {
		c.order.Remove(el)
		delete(c.files, path)
		c.size -= el.Value.(cachedFile).size
	}
}

func (c *imageCache) add(path string, size int64) {
	if el, ok := c.files[path]; ok {
		c.size -= el.Value.(cachedFile).size
		c.order.Remove(el)
	}
	c.files[path] = c.order.PushFront(cachedFile{path, size})
	c.size += size
}

// evict deletes the least recently used renders until the cache fits its
// limit, keeping the render just made.
func (c *imageCache) evict(keep string) {
	for c.size > c.limit {
		el := c.order.Back()
		if el == nil {
			return
		}
		f := el.Value.(cachedFile)
		if f.path == keep {
			return
		}
		c.order.Remove(el)
		delete(c.files, f.path)
		c.size -= f.size
		os.Remove(f.path)
	}
}

func (c *imageCache) index() {
	c.load.Do(func() {
		type found struct {
			path string
			size int64
			used time.Time
		}
		var files []found
		filepath.WalkDir(c.dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if strings.Contains(d.Name(), ".tmp-") {
				os.Remove(p)
				return nil
			}
			if info, err := d.Info(); err == nil {
				files = append(files, found{p, info.Size(), info.ModTime()})
			}
			return nil
		})
		slices.SortFunc(files, func(a, b found) int { return a.used.Compare(b.used) })

		c.mu.Lock()
		defer c.mu.Unlock()
		for _, f := range files {
			c.add(f.path, f.size)
		}
		c.evict("")
	})
}

// ParseTransform reads a transform from query parameters such as
// ?width=320&height=200&format=webp&quality=75&fit=cover.
func ParseTransform(q url.Values) (Transform, error) {
	t := Transform{Format: q.Get("format"), Fit: q.Get("fit")}
	for _, f := range []struct {
		name string
		dst  *int
	}{{"width", &t.Width}, {"height", &t.Height}, {"quality", &t.Quality}} {
		if v := q.Get(f.name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				return t, fmt.Errorf("%w: %s must be a whole number", tursodb.ErrInvalid, f.name)
			}
			*f.dst = n
		}
	}
	return t, nil
}
