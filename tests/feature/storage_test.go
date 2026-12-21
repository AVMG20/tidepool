package feature_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/webtest"
	"golang.org/x/image/webp"
)

func TestFilesCanBeUploadedDownloadedAndDeleted(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	api.PostJSON("/api/v1/projects/"+f.project.Ref+"/buckets", map[string]any{"name": "docs"}).AssertCreated().AssertJSONPath("public", false)
	object := "/storage/v1/" + f.project.Ref + "/object/docs/notes/hello.txt"

	api.PutBody(object, "text/plain", []byte("hello")).AssertOK().
		AssertJSONPath("name", "notes/hello.txt").
		AssertJSONPath("size", 5)

	res := api.Get(object).AssertOK().AssertSee("hello").AssertHeader("Cache-Control", "private, max-age=60")
	etag := res.Header.Get("ETag")
	api.WithHeader("If-None-Match", etag).Get(object).AssertNotModified()
	client.Get(object).AssertUnauthorized()
	client.WithToken(f.anon).Get(object).AssertForbidden()
	client.WithToken(f.anon).GetJSON("/api/v1/projects/" + f.project.Ref + "/buckets/docs/objects").AssertForbidden()
	client.WithToken(f.anon).PutBody(object, "text/plain", []byte("x")).AssertForbidden()

	api.Upload("/storage/v1/"+f.project.Ref+"/object/docs/form.txt", nil, webtest.File{Field: "file", Name: "form.txt", Content: []byte("from a form")}).AssertOK().AssertJSONPath("size", 11)
	api.GetJSON("/api/v1/projects/"+f.project.Ref+"/buckets/docs/objects?prefix=notes/").AssertOK().
		AssertJSONCount("", 1).
		AssertJSONPath("0.name", "notes/hello.txt")
	api.GetJSON("/api/v1/projects/"+f.project.Ref+"/buckets/docs/objects?limit=1").AssertOK().
		AssertJSONCount("", 1).AssertJSONPath("0.name", "form.txt")
	api.GetJSON("/api/v1/projects/"+f.project.Ref+"/buckets/docs/objects?limit=1&offset=1").AssertOK().
		AssertJSONCount("", 1).AssertJSONPath("0.name", "notes/hello.txt")

	api.Delete(object).AssertNoContent()
	api.Get(object).AssertNotFound()
	api.DeleteJSON("/api/v1/projects/" + f.project.Ref + "/buckets/docs/objects/form.txt").AssertNoContent()
	api.PutBody("/storage/v1/"+f.project.Ref+"/object/docs/..%2F..%2Fescape.txt", "text/plain", []byte("x")).AssertBadRequest()
	api.PutBody("/storage/v1/"+f.project.Ref+"/object/missing/a.txt", "text/plain", []byte("x")).AssertNotFound()
}

func TestPublicBucketsAreReadableWithoutAKey(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	api.PostJSON("/api/v1/projects/"+f.project.Ref+"/buckets", map[string]any{"name": "avatars", "public": true, "allowed_mime_types": []string{"image/*"}, "file_size_limit": 1 << 20}).AssertCreated()
	object := "/storage/v1/" + f.project.Ref + "/object/avatars/me.png"

	api.PutBody(object, "image/png", testPNG(t, 64, 32)).AssertOK().AssertJSONPath("content_type", "image/png")
	api.PutBody("/storage/v1/"+f.project.Ref+"/object/avatars/me.txt", "text/plain", []byte("x")).AssertUnsupportedMediaType()

	client.Get(object).AssertOK().AssertHeader("Content-Type", "image/png").AssertHeader("Cache-Control", "public, max-age=3600")
	client.WithToken(f.anon).Get(object).AssertOK()
	client.Get("/storage/v1/" + f.project.Ref + "/render/avatars/me.png?width=16").AssertOK()
}

func TestImagesAreRenderedCachedAndInvalidated(t *testing.T) {
	storage := t.TempDir()
	client := platform(t, map[string]string{"TIDEPOOL_STORAGE_DIR": storage})
	f := newProject(t, client)
	api := client.WithToken(f.service)
	api.PostJSON("/api/v1/projects/"+f.project.Ref+"/buckets", map[string]any{"name": "img"}).AssertCreated()
	object := "/storage/v1/" + f.project.Ref + "/object/img/photo.png"
	render := "/storage/v1/" + f.project.Ref + "/render/img/photo.png"
	api.PutBody(object, "image/png", testPNG(t, 64, 32)).AssertOK()

	res := api.Get(render+"?width=16&format=webp&quality=70").AssertOK().AssertHeader("Content-Type", "image/webp")
	img, err := webp.Decode(strings.NewReader(res.Body))
	if err != nil {
		t.Fatalf("the render is not a WebP image: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 16 || b.Dy() != 8 {
		t.Fatalf("the render is %dx%d, want 16x8", b.Dx(), b.Dy())
	}
	cover := api.Get(render+"?width=10&height=10&format=png&fit=cover").AssertOK().AssertHeader("Content-Type", "image/png")
	if cfg, err := png.DecodeConfig(strings.NewReader(cover.Body)); err != nil || cfg.Width != 10 || cfg.Height != 10 {
		t.Fatalf("cover render is %+v (%v), want 10x10", cfg, err)
	}
	api.WithHeader("If-None-Match", res.Header.Get("ETag")).Get(render + "?width=16&format=webp&quality=70").AssertNotModified()
	if n := cached(t, storage); n != 2 {
		t.Fatalf("want 2 cached renders, got %d", n)
	}

	api.PutBody(object, "image/png", testPNG(t, 32, 32)).AssertOK()
	if n := cached(t, storage); n != 0 {
		t.Fatalf("overwriting the image should drop its renders, %d left", n)
	}
	api.Get(render + "?width=16").AssertOK()
	api.Delete(object).AssertNoContent()
	if n := cached(t, storage); n != 0 {
		t.Fatalf("deleting the image should drop its renders, %d left", n)
	}

	api.Get(render + "?width=99999").AssertNotFound()
	api.PutBody(object, "image/png", testPNG(t, 8, 8)).AssertOK()
	api.Get(render + "?width=99999").AssertBadRequest()
	api.Get(render + "?format=gif").AssertBadRequest()
}

func TestUploadsStopWhenTheStorageQuotaIsUsedUp(t *testing.T) {
	client := platform(t, map[string]string{"TIDEPOOL_DEFAULT_QUOTA_BYTES": "1"})
	f := newProject(t, client)
	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/buckets", map[string]any{"name": "docs"}).AssertCreated()

	client.WithToken(f.service).PutBody("/storage/v1/"+f.project.Ref+"/object/docs/a.txt", "text/plain", []byte("x")).
		AssertStatus(507).
		AssertJSONPath("error.code", "quota_exceeded")
}

func cached(t *testing.T, storage string) int {
	t.Helper()
	n := 0
	filepath.WalkDir(filepath.Join(storage, "cache", "images"), func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		for y := range h {
			img.Set(x, y, color.NRGBA{uint8(x * 4), uint8(y * 4), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestStoredFilesCannotScriptTheDashboardOrigin(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	api.PostJSON("/api/v1/projects/"+f.project.Ref+"/buckets", map[string]any{"name": "site", "public": true}).AssertCreated()
	page := "/storage/v1/" + f.project.Ref + "/object/site/index.html"
	api.PutBody(page, "text/html", []byte("<script>fetch('/admin')</script>")).AssertOK()

	res := client.Get(page).AssertOK().AssertHeader("X-Content-Type-Options", "nosniff")
	if csp := res.Header.Get("Content-Security-Policy"); !strings.HasPrefix(csp, "sandbox") {
		t.Fatalf("want a sandboxing CSP, got %q", csp)
	}
}

func TestDeletingAProjectRemovesItsFilesAndRenders(t *testing.T) {
	storage := t.TempDir()
	client := platform(t, map[string]string{"TIDEPOOL_STORAGE_DIR": storage})
	f := newProject(t, client)
	other := newProject(t, client)
	for _, p := range []fixture{f, other} {
		api := client.WithToken(p.service)
		api.PostJSON("/api/v1/projects/"+p.project.Ref+"/buckets", map[string]any{"name": "img"}).AssertCreated()
		api.PutBody("/storage/v1/"+p.project.Ref+"/object/img/photo.png", "image/png", testPNG(t, 16, 16)).AssertOK()
		api.Get("/storage/v1/" + p.project.Ref + "/render/img/photo.png?width=8").AssertOK()
	}
	if n := cached(t, storage); n != 2 {
		t.Fatalf("want 2 cached renders, got %d", n)
	}

	pat := accountToken(t, client, f.user)
	client.WithToken(pat).DeleteJSON("/api/v1/projects/" + f.project.Ref).AssertNoContent()

	if _, err := os.Stat(filepath.Join(storage, "objects", f.project.Ref)); !os.IsNotExist(err) {
		t.Fatal("the project's stored files should be gone")
	}
	if _, err := os.Stat(filepath.Join(storage, "objects", other.project.Ref, "img", "photo.png")); err != nil {
		t.Fatal("another project's files must stay")
	}
	if n := cached(t, storage); n != 1 {
		t.Fatalf("only the other project's render should remain, got %d", n)
	}
}

func TestFilesAreServedAsAttachmentsOnRequest(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	c := client.WithToken(f.service)
	c.PostJSON("/api/v1/projects/"+f.project.Ref+"/buckets", map[string]any{"name": "files"}).AssertCreated()
	base := "/storage/v1/" + f.project.Ref + "/object/files/"
	c.PutBody(base+"docs/a.txt", "text/plain", []byte("hello")).AssertOK()

	c.Get(base + "docs/a.txt").AssertOK().AssertHeaderMissing("Content-Disposition")
	c.Get(base+"docs/a.txt?download=1").AssertOK().AssertHeader("Content-Disposition", "attachment; filename=a.txt")

	c.PutBody(base+"docs/a.txt/b.txt", "text/plain", []byte("x")).AssertBadRequest()
	c.PutBody(base+"docs", "text/plain", []byte("x")).AssertBadRequest()
}
