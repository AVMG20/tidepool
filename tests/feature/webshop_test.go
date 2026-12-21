package feature_test

import (
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/access"
	"app/tursodb"
)

// orderRules runs twice for every order: before_insert snapshots the
// product's price and checks the stock, after_insert takes the stock and
// writes an audit row in the same transaction.
const orderRules = `package main

import (
	"fmt"

	"tidepool"
)

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if w.Phase == "after" {
		return reserve(ctx, w)
	}

	qty := number(w.New["quantity"])
	if qty < 1 {
		return tidepool.Reject(422, "quantity must be at least 1")
	}
	product, err := ctx.DB.First("SELECT name, price, stock FROM products WHERE id = ?", w.New["product_id"])
	if err != nil {
		return err
	}
	if product == nil {
		return tidepool.Reject(422, "unknown product")
	}
	if number(product["stock"]) < qty {
		return tidepool.Reject(422, fmt.Sprintf("only %v of %v left", product["stock"], product["name"]))
	}
	w.New["unit_price"] = product["price"]
	w.New["total"] = number(product["price"]) * qty
	w.New["status"] = "placed"
	return nil
}

func reserve(ctx *tidepool.Context, w *tidepool.Write) error {
	qty := number(w.New["quantity"])
	product, err := ctx.DB.First("SELECT stock FROM products WHERE id = ?", w.New["product_id"])
	if err != nil {
		return err
	}
	if _, err := ctx.DB.Update("products", tidepool.Where{"id": w.New["product_id"]}, map[string]any{"stock": number(product["stock"]) - qty}); err != nil {
		return err
	}
	if _, err := ctx.DB.Insert("audit", map[string]any{"action": fmt.Sprintf("order %v reserved %v", w.New["id"], qty)}); err != nil {
		return err
	}
	if qty >= 100 {
		return tidepool.Reject(422, "orders of 100 or more need approval")
	}
	return nil
}

func number(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	}
	return 0
}
`

const orderNotify = `package main

import "tidepool"

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	ctx.Log("emailing a receipt for order", w.New["id"], "total", w.New["total"])
	return nil
}
`

func TestHooksRunAWebshop(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ctx := client.Context()
	pdb := projectDB(t, client, f)
	for _, def := range []tursodb.TableDef{
		{Name: "products", Columns: []tursodb.ColumnDef{{Name: "name", Type: tursodb.KindText}, {Name: "price", Type: tursodb.KindReal}, {Name: "stock", Type: tursodb.KindInteger}}},
		{Name: "orders", Columns: []tursodb.ColumnDef{
			{Name: "product_id", Type: tursodb.KindInteger},
			{Name: "quantity", Type: tursodb.KindInteger},
			{Name: "unit_price", Type: tursodb.KindReal, ReadOnly: true},
			{Name: "total", Type: tursodb.KindReal, ReadOnly: true},
			{Name: "status", Type: tursodb.KindText, ReadOnly: true},
		}},
		{Name: "audit", Columns: []tursodb.ColumnDef{{Name: "action", Type: tursodb.KindText}}},
	} {
		if _, err := pdb.CreateTable(ctx, def); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pdb.Insert(ctx, "products", []map[string]any{{"name": "Kettle", "price": 24.5, "stock": 150}}, tursodb.Actor{Role: "service", Source: "test"}); err != nil {
		t.Fatal(err)
	}

	api := client.WithToken(f.service)
	fns := "/api/v1/projects/" + f.project.Ref + "/functions"
	api.PostJSON(fns, map[string]any{"slug": "order-rules", "http": false, "source": orderRules, "hooks": []map[string]string{
		{"table": "orders", "event": "before_insert"}, {"table": "orders", "event": "after_insert"},
	}}).AssertCreated().AssertJSONPath("build_error", nil)
	api.PostJSON(fns, map[string]any{"slug": "order-notify", "http": false, "source": orderNotify, "hooks": []map[string]string{
		{"table": "orders", "event": "on_insert"},
	}}).AssertCreated().AssertJSONPath("build_error", nil)

	jwt, err := access.SignJWT(&f.project, map[string]any{"sub": "user-1", "email": "ada@example.com"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	shop := client.WithToken(jwt)
	orders := "/rest/v1/" + f.project.Ref + "/orders"
	stock := func() int64 {
		rows, _, err := pdb.Select(ctx, "products", tursodb.Query{})
		if err != nil {
			t.Fatal(err)
		}
		return rows[0]["stock"].(int64)
	}
	count := func(table string) int {
		rows, _, err := pdb.Select(ctx, table, tursodb.Query{})
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}

	shop.PostJSON(orders, map[string]any{"product_id": 1, "quantity": 2}).AssertCreated().
		AssertJSONPath("0.unit_price", 24.5).AssertJSONPath("0.total", 49.0).AssertJSONPath("0.status", "placed")
	if stock() != 148 || count("audit") != 1 {
		t.Fatalf("the after hook should take the stock and audit in the same write: stock %d, audit %d", stock(), count("audit"))
	}

	shop.PostJSON(orders, map[string]any{"product_id": 1, "quantity": 1, "total": 0}).AssertStatus(400).
		AssertJSONPathWhere("error.message", func(m string) bool { return strings.Contains(m, "read-only") })
	shop.PostJSON(orders, map[string]any{"product_id": 1, "quantity": 500}).AssertUnprocessable().
		AssertJSONPath("error.message", "only 148 of Kettle left")
	shop.PostJSON(orders, map[string]any{"product_id": 1, "quantity": 120}).AssertUnprocessable().
		AssertJSONPath("error.message", "orders of 100 or more need approval")
	if stock() != 148 || count("orders") != 1 || count("audit") != 1 {
		t.Fatalf("rejected orders must leave nothing behind: stock %d, orders %d, audit %d", stock(), count("orders"), count("audit"))
	}

	if err := client.Tick("functions:on-hooks"); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("function_logs", db.Values{"trigger": "on_insert", "level": "log", "message": "emailing a receipt for order 1 total 49"})

	api.GetJSON("/api/v1/projects/"+f.project.Ref+"/hooks").AssertOK().AssertJSONCount("", 3).
		AssertJSONPath("0.event", "before_insert").AssertJSONPath("1.event", "after_insert").
		AssertJSONPath("2.phase", "on").AssertJSONPath("2.function", "order-notify")

	api.PostJSON(fns+"/order-rules/invoke", map[string]any{"event": "after_insert", "new": map[string]any{"id": 9, "product_id": 1, "quantity": 3}}).AssertOK().
		AssertJSONPath("accepted", true)
	if stock() != 148 || count("audit") != 1 {
		t.Fatal("a test run of an after hook must be rolled back")
	}
}

func TestHooksCannotRecurseForever(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	pdb := projectDB(t, client, f)
	if _, err := pdb.CreateTable(client.Context(), tursodb.TableDef{Name: "echoes", Columns: []tursodb.ColumnDef{{Name: "n", Type: tursodb.KindInteger}}}); err != nil {
		t.Fatal(err)
	}
	client.WithToken(f.service).PostJSON("/api/v1/projects/"+f.project.Ref+"/functions", map[string]any{
		"slug": "echo", "http": false, "hooks": []map[string]string{{"table": "echoes", "event": "after_insert"}},
		"source": `package main

import "tidepool"

func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	_, err := ctx.DB.Insert("echoes", map[string]any{"n": w.New["n"].(int64) + 1})
	return err
}
`,
	}).AssertCreated()

	client.WithToken(f.service).PostJSON("/rest/v1/"+f.project.Ref+"/echoes", map[string]any{"n": 1}).AssertUnprocessable().
		AssertJSONPathWhere("error.message", func(m string) bool { return strings.Contains(m, "levels deep") })
	if rows, _, _ := pdb.Select(client.Context(), "echoes", tursodb.Query{}); len(rows) != 0 {
		t.Fatalf("the whole chain should roll back, got %v", rows)
	}
}
