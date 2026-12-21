package objects

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"app/models"
	"app/tursodb"
)

func TestObjectNamesCannotEscapeTheBucket(t *testing.T) {
	s := NewStore(t.TempDir(), 1<<20)
	project := &models.Project{Ref: "testproject"}
	bucket := models.Bucket{Name: "files"}

	for _, name := range []string{"../secret", "a/../../b", "/etc/passwd", "a//b", "./a", "a\\b", ""} {
		if _, err := s.write(project.Ref, bucket, Upload{Name: name, Body: strings.NewReader("x")}, nil); !errors.Is(err, tursodb.ErrInvalid) {
			t.Errorf("Put(%q) = %v, want ErrInvalid", name, err)
		}
	}
	if _, err := s.write(project.Ref, bucket, Upload{Name: "docs/a.txt", Body: strings.NewReader("x")}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestBucketLimitsAreEnforced(t *testing.T) {
	s := NewStore(t.TempDir(), 1<<20)
	project := &models.Project{Ref: "testproject"}
	limit := int64(4)
	bucket := models.Bucket{Name: "avatars", FileSizeLimit: &limit}
	bucket.AllowedMimeTypes.V = []string{"image/*"}

	if _, err := s.write(project.Ref, bucket, Upload{Name: "a.png", Body: bytes.NewReader(pngBytes(t, 4, 4))}, nil); !errors.Is(err, ErrTooLarge) {
		t.Errorf("want ErrTooLarge, got %v", err)
	}
	bucket.FileSizeLimit = nil
	if _, err := s.write(project.Ref, bucket, Upload{Name: "a.txt", Body: strings.NewReader("hi")}, nil); !errors.Is(err, ErrMimeType) {
		t.Errorf("want ErrMimeType, got %v", err)
	}
}

func TestRendersAreEvictedLeastRecentlyUsedFirst(t *testing.T) {
	ctx := context.Background()
	project := &models.Project{Ref: "testproject"}
	bucket := models.Bucket{Name: "img"}
	cover, contain, fill := Transform{Width: 8, Fit: "cover"}, Transform{Width: 8, Fit: "contain"}, Transform{Width: 8, Fit: "fill"}

	probe := NewStore(t.TempDir(), 1<<30)
	if _, err := probe.write(project.Ref, bucket, Upload{Name: "a.png", Body: bytes.NewReader(pngBytes(t, 32, 16))}, nil); err != nil {
		t.Fatal(err)
	}
	r, err := probe.Render(ctx, project.Ref, bucket.Name, "a.png", Transform{Width: 8})
	if err != nil {
		t.Fatal(err)
	}
	size := fileSize(t, r.Path)

	s := NewStore(t.TempDir(), 2*size)
	if _, err := s.write(project.Ref, bucket, Upload{Name: "a.png", Body: bytes.NewReader(pngBytes(t, 32, 16))}, nil); err != nil {
		t.Fatal(err)
	}
	a := renderPath(t, s, cover)
	b := renderPath(t, s, contain)
	renderPath(t, s, cover)
	c := renderPath(t, s, fill)

	for path, want := range map[string]bool{a: true, b: false, c: true} {
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s exists = %v, want %v", filepath.Base(path), err == nil, want)
		}
	}
	if s.images.size > 2*size {
		t.Errorf("cache holds %d bytes, over its %d limit", s.images.size, 2*size)
	}

	if _, err := s.write(project.Ref, bucket, Upload{Name: "a.png", Body: bytes.NewReader(pngBytes(t, 16, 16))}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a); err == nil {
		t.Error("overwriting the object should remove its renders")
	}
	if s.images.size != 0 {
		t.Errorf("cache size is %d after invalidation, want 0", s.images.size)
	}
}

func renderPath(t *testing.T, s *Store, tr Transform) string {
	t.Helper()
	r, err := s.Render(context.Background(), "testproject", "img", "a.png", tr)
	if err != nil {
		t.Fatal(err)
	}
	return r.Path
}

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		for y := range h {
			img.Set(x, y, color.NRGBA{uint8(x * 8), uint8(y * 8), 200, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestResizingRefusesHugeResults(t *testing.T) {
	// 5000 wide would make this 1x4000 strip 20 million pixels high.
	strip := image.NewNRGBA(image.Rect(0, 0, 1, 4000))
	if _, err := resize(strip, Transform{Width: 5000}); !errors.Is(err, tursodb.ErrInvalid) {
		t.Fatalf("resize = %v, want ErrInvalid", err)
	}
	if img, err := resize(strip, Transform{Height: 100}); err != nil || img.Bounds().Dy() != 100 {
		t.Fatalf("resize to 100 high: %v", err)
	}
}
