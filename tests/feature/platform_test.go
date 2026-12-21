package feature_test

import (
	"strconv"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/vite"

	"app/database/factories"
	"app/models"
	"app/projects"
	"app/services"
	"app/tests"
)

// platform is a test client whose project databases and stored files live
// in temporary directories. It visits pages as Inertia does, so they come
// back as JSON without rendering the HTML shell and its built assets.
func platform(t *testing.T, env ...map[string]string) *laraveltest.Client {
	vars := map[string]string{
		"TIDEPOOL_DATA_DIR":    t.TempDir(),
		"TIDEPOOL_STORAGE_DIR": t.TempDir(),

		"TIDEPOOL_ALLOW_PRIVATE_NETWORK": "false",
	}
	for _, e := range env {
		for k, v := range e {
			vars[k] = v
		}
	}
	client := tests.New(t, laraveltest.Env(vars))
	t.Cleanup(services.From(client.Context()).Turso.Close)

	version, _ := vite.From(client.Context()).ManifestHash()
	return client.WithHeader("X-Inertia", "true").WithHeader("X-Inertia-Version", version)
}

type fixture struct {
	user    models.User
	project models.Project
	anon    string
	service string
}

// newProject creates a user with a project and returns its keys.
func newProject(t *testing.T, client *laraveltest.Client) fixture {
	t.Helper()
	user := client.Create(factories.User)
	project, anon, service, err := projects.Create(client.Context(), &user, "Demo")
	if err != nil {
		t.Fatal(err)
	}
	return fixture{user: user, project: project, anon: anon, service: service}
}

func itoa(n int64) string {
	return strconv.FormatInt(n, 10)
}
