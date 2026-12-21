package feature_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFunctionsCannotImportUnsafePackages(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref + "/functions"

	for i, imp := range []string{`"os"`, `x "os/exec"`, `. "reflect"`, `_ "unsafe"`, `"syscall"`, `"net"`, `"net/http"`, `"io/fs"`, `"plugin"`, `"runtime"`, `"io/ioutil"`, `"path/filepath"`} {
		source := "package main\n\nimport " + imp + "\n\nfunc Handle() {}"
		api.PostJSON(base, map[string]any{"slug": "bad" + itoa(int64(i)), "source": source}).AssertCreated().
			AssertJSONPathWhere("build_error", func(msg string) bool { return strings.Contains(msg, "not allowed") })
	}
}

func TestFunctionsCannotReachPrivateNetworksOrOtherFiles(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	todos(t, client, f)
	api := client.WithToken(f.service)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("internal")) }))
	t.Cleanup(srv.Close)
	api.PutJSON("/api/v1/projects/"+f.project.Ref+"/secrets/TARGET", map[string]any{"value": srv.URL}).AssertOK()

	api.PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{"slug": "probe", "public": true, "source": `package main

import "tidepool"

func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	if req.Path == "/raw" {
		_, err := ctx.DB.db.SQL.Exec("CREATE TABLE sneaky (x)")
		return nil, err
	}
	if req.Path == "/sql" {
		_, err := ctx.DB.Exec("VACUUM INTO '/tmp/tidepool-escape.db'")
		return nil, err
	}
	res, err := ctx.Fetch("GET", ctx.Env("TARGET"), nil, nil)
	if err != nil {
		return nil, err
	}
	return res.Text(), nil
}
`}).AssertCreated().AssertJSONPath("build_error", nil)

	url := "/functions/v1/" + f.project.Ref + "/probe"
	client.GetJSON(url).AssertInternalServerError().
		AssertJSONPathWhere("error.message", func(msg string) bool { return strings.Contains(msg, "not allowed") })
	client.GetJSON(url+"/sql").AssertInternalServerError().
		AssertJSONPathWhere("error.message", func(msg string) bool { return strings.Contains(msg, "VACUUM INTO") })

	client.GetJSON(url+"/raw").AssertInternalServerError().
		AssertJSONPathWhere("error.message", func(msg string) bool { return strings.Contains(msg, "unexported field") })

	res := client.Get(url)
	if csp := res.Header.Get("Content-Security-Policy"); !strings.HasPrefix(csp, "sandbox") {
		t.Fatalf("function responses need a sandboxing CSP, got %q", csp)
	}
}
