package feature_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	laravel "go.laravel.com"

	"app/tests"
)

func TestTheAPIReportsLaravelsVersion(t *testing.T) {
	client := tests.New(t)

	client.GetJSON("/api/version").AssertOK().AssertJSON(map[string]string{"laravel": laravel.Version, "tidepool": "0.1.0"})
}

func TestPublicSurfacesAllowOtherOrigins(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)

	for _, path := range []string{
		"/rest/v1/" + f.project.Ref + "/todos",
		"/auth/v1/" + f.project.Ref + "/token",
		"/storage/v1/" + f.project.Ref + "/object/docs/a.txt",
		"/functions/v1/" + f.project.Ref + "/hello",
		"/mcp/" + f.project.Ref,
		"/api/v1/projects/" + f.project.Ref + "/tables",
	} {
		req := httptest.NewRequest(http.MethodOptions, path, nil)
		req.Header.Set("Origin", "https://app.example.com")
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "authorization,content-type,apikey")
		res := client.Do(req)
		if res.Header.Get("Access-Control-Allow-Origin") == "" {
			t.Errorf("%s: no CORS preflight answer (status %d)", path, res.Status)
		}
	}
}
