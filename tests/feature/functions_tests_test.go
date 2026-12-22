package feature_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/model"

	"app/functions"
	"app/models"
	"app/tursodb"
)

const ordersSource = `package main

import (
	"errors"
	"strings"

	"tidepool"
)

func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	if req.Path == "/pay" {
		res, err := ctx.Fetch("POST", "https://pay.example.com/charges", map[string]any{"key": ctx.Env("PAY_KEY")}, nil)
		if err != nil {
			return nil, err
		}
		return res.Text(), nil
	}
	return map[string]any{"role": ctx.User.Role, "id": ctx.User.ID, "q": req.Query["q"]}, nil
}

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	switch w.Phase + w.Table {
	case "beforeposts":
		w.New["title"] = clean(w.New["title"])
		if w.New["title"] == "" {
			return tidepool.Reject(422, "a post needs a title")
		}
	case "onposts":
		ctx.Log("new post", w.New["title"])
		if _, err := ctx.DB.Insert("audit", map[string]any{"action": "post"}); err != nil {
			return err
		}
		return ctx.Queue("orders", map[string]any{"post": w.New["id"]})
	}
	return nil
}

func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	if job.Schedule == "" && string(job.Payload) == "null" {
		return errors.New("no payload")
	}
	_, err := ctx.DB.Insert("audit", map[string]any{"action": "job"})
	return err
}

func clean(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}
`

const ordersTests = `package main

import (
	"strings"

	"tidepool"
)

func TestCleansTitles(t *tidepool.T) {
	t.Equal(clean("  a "), "a")
	t.Equal(len(t.Rows("posts", nil)), 0)

	rows := t.Seed("posts", map[string]any{"title": "  Hi  ", "public": true})
	t.Equal(rows[0]["title"], "Hi")
	t.Equal(rows[0]["id"], 1)

	t.Equal(len(t.Rows("audit", tidepool.Where{"action": "post"})), 1)
	t.Equal(len(t.Jobs()), 1)
	t.Equal(t.Jobs()[0].Function, "orders")
	t.Equal(string(t.Jobs()[0].Payload), "{\"post\":1}")
}

func TestRejects(t *tidepool.T) {
	for _, tc := range []struct {
		title  string
		status int
	}{{"", 422}, {"  ", 422}, {"ok", 201}} {
		t.Run("title "+tc.title, func(t *tidepool.T) {
			res := t.As(tidepool.User{}).Insert("posts", map[string]any{"title": tc.title, "public": true})
			t.Equal(res.Status, tc.status)
			if tc.status == 422 {
				t.Equal(res.Error, "a post needs a title")
			}
		})
	}
	t.Equal(len(t.Rows("posts", nil)), 1)
}

func TestHandle(t *tidepool.T) {
	res := t.As(tidepool.User{ID: "u1", Email: "ada@example.com"}).Get("/?q=5")
	t.Equal(res.Status, 200)
	t.Equal(res.Body, map[string]any{"role": "authenticated", "id": "u1", "q": "5"})

	t.Equal(t.Post("/pay", nil).Status, 500)

	t.Setenv("PAY_KEY", "secret")
	t.FakeFetch("https://pay.example.com/", &tidepool.Response{Status: 200, Body: "paid"})
	t.Equal(t.Post("/pay", nil).Text(), "paid")
	calls := t.Fetched()
	t.Equal(len(calls), 2)
	t.Equal(calls[1].Text(), "{\"key\":\"secret\"}")
}

func TestJob(t *tidepool.T) {
	t.Equal(t.Job(map[string]any{"post": 1}), nil)
	t.Equal(t.Schedule("@daily"), nil)
	t.Equal(len(t.Rows("audit", nil)), 2)
	if err := t.Job(nil); err == nil || !strings.Contains(err.Error(), "no payload") {
		t.Errorf("want an error, got %v", err)
	}
}
`

func ordersFunction(source, tests string) map[string]any {
	return map[string]any{
		"slug": "orders", "source": source, "tests": tests,
		"hooks": []map[string]string{{"table": "posts", "event": "before_insert"}, {"table": "posts", "event": "on_insert"}},
	}
}

func TestFunctionTestsRunBeforeDeploying(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	client := platform(t)
	f := newProject(t, client)
	pdb := blogTables(t, client, f)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref

	api.PostJSON(base+"/functions", ordersFunction(ordersSource, ordersTests)).AssertCreated().AssertJSONPath("version", 1.0)

	broken := strings.Replace(ordersSource, "strings.TrimSpace(s)", "s", 1)
	res := api.PatchJSON(base+"/functions/orders", map[string]any{"source": broken})
	res.AssertStatus(422).AssertJSONPath("error.code", "tests_failed").
		AssertJSONPath("error.report.passed", 4.0).
		AssertJSONPath("error.report.failed", 3.0).
		AssertJSONPath("error.report.tests.0.name", "TestCleansTitles").
		AssertJSONPath("error.report.tests.0.failures.0.line", 10.0).
		AssertJSONPath("error.report.tests.0.failures.0.message", `got "  a ", want "a"`)
	api.GetJSON(base+"/functions/orders").AssertOK().AssertJSONPath("source", ordersSource).AssertJSONPath("version", 1.0)

	api.PatchJSON(base+"/functions/orders", map[string]any{"source": "package main\nfunc Hook( {"}).AssertStatus(422).AssertJSONPath("error.code", "tests_failed")
	api.PostJSON(base+"/functions/orders/tests", map[string]any{"source": broken}).AssertOK().AssertJSONPath("ok", false)
	api.PostJSON(base+"/functions/orders/tests", map[string]any{}).AssertOK().AssertJSONPath("ok", true).AssertJSONPath("passed", 7.0)
	api.PostJSON(base+"/tests", nil).AssertOK().AssertJSONPath("0.function", "orders").AssertJSONPath("0.ok", true)

	api.PatchJSON(base+"/functions/orders", map[string]any{"source": broken, "skip_tests": true}).AssertOK().AssertJSONPath("version", 2.0)
	api.PatchJSON(base+"/functions/orders", map[string]any{"description": "Orders"}).AssertOK()
	api.PatchJSON(base+"/functions/orders", map[string]any{"tests": " "}).AssertOK().AssertJSONPath("tests", "")
	api.PostJSON(base+"/functions/orders/tests", map[string]any{}).AssertStatus(400)

	if posts, _, err := pdb.Select(client.Context(), "posts", tursodb.Query{}); err != nil || len(posts) != 2 {
		t.Errorf("tests should not touch the project's data, got %v (%v)", posts, err)
	}
	if jobs, err := model.Query[models.FunctionJob]().Count(client.Context()); err != nil || jobs != 0 {
		t.Errorf("tests should not queue jobs, got %d", jobs)
	}
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), "tidepool-tests-*")); len(left) > 0 {
		t.Errorf("test databases should be removed, got %v", left)
	}
}

func TestFunctionTestsReportWhatWentWrong(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	blogTables(t, client, f)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref + "/functions"
	api.PostJSON(base, ordersFunction(ordersSource, "")).AssertCreated()

	run := func(body string) map[string]any {
		t.Helper()
		var report map[string]any
		res := api.PostJSON(base+"/orders/tests", map[string]any{"tests": "package main\n\nimport \"tidepool\"\n\n" + body}).AssertOK()
		if err := json.Unmarshal([]byte(res.Body), &report); err != nil {
			t.Fatal(err)
		}
		return report
	}
	failures := func(report map[string]any) (out string) {
		t.Helper()
		if report["ok"] != false {
			t.Fatalf("want a failed test, got %v", report)
		}
		for _, test := range report["tests"].([]any) {
			if test := test.(map[string]any); test["ok"] == false {
				out += fmt.Sprintln(test)
			}
		}
		return out
	}

	for name, tc := range map[string]struct{ tests, want string }{
		"panic":    {"func TestA(t *tidepool.T) {\n\tvar m map[string]int\n\tm[\"a\"] = 1\n}", "panic"},
		"fatal":    {"func TestA(t *tidepool.T) {\n\tt.Fatal(\"stop\")\n\tt.Error(\"more\")\n}", "message:stop"},
		"seed":     {"func TestA(t *tidepool.T) {\n\tt.Seed(\"nope\", map[string]any{\"a\": 1})\n}", "line:6 message:seeding nope"},
		"logs":     {"func TestA(t *tidepool.T) {\n\tt.Insert(\"posts\", map[string]any{\"title\": \"x\"})\n\tt.Rows(\"posts\", nil)\n\tt.Error(\"no\")\n}", "orders: new post x"},
		"subtests": {"func TestA(t *tidepool.T) {\n\tt.Run(\"one\", func(t *tidepool.T) { t.Fatal(\"bad\") })\n}", "TestA/one"},
		"helper":   {"func check(t *tidepool.T) {\n\tt.Error(\"no\")\n}\n\nfunc TestA(t *tidepool.T) { check(t) }", "line:6"},
		"endless":  {"func TestA(t *tidepool.T) {\n\tt.Run(\"one\", func(t *tidepool.T) {})\n\tt.Run(\"two\", func(t *tidepool.T) { for { } })\n}", "longer than 10s]] logs:[] name:TestA/two"},
		"loop":     {"func TestA(t *tidepool.T) {\n\tm := map[string]any{}\n\tm[\"m\"] = m\n\tt.Equal(m, 1)\n\tt.Error(m)\n}", "holds itself"},
		"deep":     {"func deep(n int) int { return deep(n+1) + 1 }\n\nfunc TestA(t *tidepool.T) { deep(1) }", "stack overflow"},
		"flood":    {"func TestA(t *tidepool.T) {\n\tfor i := range 10000 {\n\t\tt.Log(i)\n\t}\n\tt.Error(\"no\")\n}", "no room left"},
	} {
		if got := failures(run(tc.tests)); !strings.Contains(got, tc.want) {
			t.Errorf("%s: want %q in %s", name, tc.want, got)
		}
	}
	for want, tests := range map[string]string{
		"there are no tests":          "func helper() {}",
		"6:2":                         "func TestA(t *tidepool.T) {\n\tnope()\n}",
		"must be func(t *tidepool.T)": "func TestA() {}",
		`give "bytes" another name`:   "import strings \"bytes\"\n\nfunc TestA(t *tidepool.T) { t.Log(strings.Clone(nil)) }",
		`import "os" is not allowed`:  "import \"os\"\n\nfunc TestA(t *tidepool.T) { os.Exit(1) }",
	} {
		if report := run(tests); !strings.Contains(fmt.Sprint(report["error"]), want) {
			t.Errorf("want %q, got %v", want, report)
		}
	}
}

// A save whose tests take a while doesn't undo what was saved meanwhile.
func TestSlowTestsDoNotOverwriteAnotherSave(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	blogTables(t, client, f)
	base := "/api/v1/projects/" + f.project.Ref + "/functions"
	client.WithToken(f.service).PostJSON(base, ordersFunction(ordersSource, "")).AssertCreated()

	slow := "package main\n\nimport (\n\t\"tidepool\"\n\t\"time\"\n)\n\nfunc TestA(t *tidepool.T) { time.Sleep(time.Second) }"
	done := make(chan int)
	go func() {
		done <- client.WithToken(f.service).PatchJSON(base+"/orders", map[string]any{"tests": slow}).Status
	}()
	time.Sleep(300 * time.Millisecond)
	client.WithToken(f.service).PatchJSON(base+"/orders", map[string]any{"source": ordersSource + "\n// v2\n"}).AssertOK()
	if status := <-done; status != 409 {
		t.Errorf("want a conflict, got %d", status)
	}
	client.WithToken(f.service).GetJSON(base+"/orders").AssertOK().AssertJSONPath("version", 2.0).AssertJSONPath("tests", "")
}

func TestMCPFunctionsNeedTests(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	blogTables(t, client, f)
	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}

	refused := func(tool string, args map[string]any, want string) {
		t.Helper()
		if text, failed := m.call(tool, args); !failed || !strings.Contains(text, want) {
			t.Fatalf("want an error with %q, got %s", want, text)
		}
	}
	args := ordersFunction(ordersSource, "")
	refused("create_function", args, "pass tests along with source")
	refused("create_function", ordersFunction(ordersSource, strings.Replace(ordersTests, `"Hi")`, `"Ho")`, 1)), `TestCleansTitles, line 14: got "Hi", want "Ho"`)
	refused("get_function", map[string]any{"slug": "orders"}, "does not exist")

	args["skip_tests"] = true
	m.ok("create_function", args)
	refused("run_tests", map[string]any{"slug": "orders"}, "has no tests")
	refused("update_function", map[string]any{"slug": "orders", "source": ordersSource}, "pass tests along with source")
	m.ok("update_function", map[string]any{"slug": "orders", "description": "Orders"})
	m.ok("update_function", map[string]any{"slug": "orders", "source": ordersSource, "tests": ordersTests})
	m.ok("update_function", map[string]any{"slug": "orders", "source": ordersSource + "\n// v2\n"})
	m.ok("create_function", map[string]any{"slug": "hello", "template": "http"})

	if reports := m.ok("run_tests", nil).([]any); len(reports) != 1 || reports[0].(map[string]any)["passed"] != 7.0 {
		t.Fatalf("unexpected reports %v", reports)
	}
	one := m.ok("run_tests", map[string]any{"name": "TestJob"}).([]any)[0].(map[string]any)["tests"].([]any)
	if len(one) != 1 || one[0].(map[string]any)["name"] != "TestJob" {
		t.Fatalf("want only TestJob, got %v", one)
	}
	refused("run_tests", map[string]any{"name": "TestNope"}, `no test named "TestNope"`)
}

// The example tests of the SDK reference pass for its webshop example.
func TestReferenceExampleTestsPass(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	pdb := projectDB(t, client, f)
	readOnly := func(name string, kind tursodb.Kind) tursodb.ColumnDef {
		return tursodb.ColumnDef{Name: name, Type: kind, ReadOnly: true}
	}
	for _, def := range []tursodb.TableDef{
		{Name: "products", Columns: []tursodb.ColumnDef{{Name: "name", Type: tursodb.KindText}, {Name: "price", Type: tursodb.KindReal}, {Name: "stock", Type: tursodb.KindInteger}}},
		{Name: "orders", Columns: []tursodb.ColumnDef{{Name: "product_id", Type: tursodb.KindInteger}, {Name: "quantity", Type: tursodb.KindInteger}, readOnly("unit_price", tursodb.KindReal), readOnly("total", tursodb.KindReal), readOnly("status", tursodb.KindText)}},
		{Name: "audit", Columns: []tursodb.ColumnDef{{Name: "action", Type: tursodb.KindText}}},
	} {
		if _, err := pdb.CreateTable(client.Context(), def); err != nil {
			t.Fatal(err)
		}
	}

	example := func(heading string) string {
		_, section, _ := strings.Cut(functions.Reference, "\n## "+heading+"\n")
		_, code, _ := strings.Cut(section, "```go\n")
		code, _, _ = strings.Cut(code, "```")
		return code
	}
	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{
		"slug": "orders", "source": example("Example: a webshop"), "tests": example("Testing"),
		"hooks": []map[string]string{{"table": "orders", "event": "before_insert"}, {"table": "orders", "event": "after_insert"}},
	}).AssertCreated().AssertJSONPath("build_error", nil)
}
