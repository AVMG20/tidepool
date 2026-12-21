package functions

import (
	_ "embed"

	"app/models"
)

// Reference is the SDK reference in Markdown, shown beside the editor and
// served to agents.
//
//go:embed reference.md
var Reference string

// FunctionTemplate is a starting point for a new function: its source and
// the triggers it is meant for.
type FunctionTemplate struct {
	Name        string                `json:"name"`
	Description string                `json:"description"`
	Source      string                `json:"source"`
	HTTP        bool                  `json:"http"`
	Hooks       []models.FunctionHook `json:"hooks"`
}

// Templates are the starting points offered to people and agents. The
// first one is used when a function is created without source.
var Templates = []FunctionTemplate{
	{Name: "http", Description: "An HTTP endpoint that reads a JSON body or query parameter and answers JSON.", Source: httpTemplate, HTTP: true, Hooks: []models.FunctionHook{}},
	{Name: "hook", Description: "A hook for every phase: before validates and changes the row, after writes elsewhere in the same transaction, on runs after commit.", Source: hookTemplate, Hooks: []models.FunctionHook{}},
	{Name: "webshop-orders", Description: "Prices an order from the products table and checks the stock (before_insert), then takes the stock and writes an audit row atomically (after_insert).", Source: ordersTemplate, Hooks: []models.FunctionHook{{Table: "orders", Event: "before_insert"}, {Table: "orders", Event: "after_insert"}}},
	{Name: "notify", Description: "Calls an external API after a row is committed (on_insert), e.g. to send an email; reads the API key from a secret.", Source: notifyTemplate, Hooks: []models.FunctionHook{{Table: "orders", Event: "on_insert"}}},
}

// FindTemplate returns the template called name.
func FindTemplate(name string) (FunctionTemplate, bool) {
	for _, t := range Templates {
		if t.Name == name {
			return t, true
		}
	}
	return FunctionTemplate{}, false
}

const httpTemplate = `package main

import (
	"strings"

	"tidepool"
)

// Handle answers requests to /functions/v1/{ref}/{slug}.
func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	var input struct {
		Name string ` + "`json:\"name\"`" + `
	}
	if req.Method == "POST" {
		if err := req.JSON(&input); err != nil {
			return nil, err
		}
	}
	if input.Name == "" {
		input.Name = req.Query["name"]
	}
	if strings.TrimSpace(input.Name) == "" {
		input.Name = "world"
	}

	ctx.Log("greeting", input.Name, "as", ctx.User.Role)
	return map[string]any{"message": "Hello, " + input.Name + "!"}, nil
}
`

const hookTemplate = `package main

import (
	"strings"

	"tidepool"
)

// Hook runs for the {table, event} pairs in the function's hooks.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	switch w.Phase {
	case "before":
		// In the write's transaction, before the row is written: validate,
		// reject, or change w.New.
		if title, ok := w.New["title"].(string); ok {
			if strings.TrimSpace(title) == "" {
				return tidepool.Reject(422, "title cannot be empty")
			}
			w.New["title"] = strings.TrimSpace(title)
		}
	case "after":
		// In the same transaction, after the row is written (w.New has its
		// id): write elsewhere with ctx.DB, or reject to roll it all back.
		ctx.Log(w.Op, "on", w.Table, "stored as", w.New["id"])
	case "on":
		// After commit: side effects outside the database, like ctx.Fetch.
		ctx.Log(w.Op, "on", w.Table, "committed")
	}
	return nil
}
`

const ordersTemplate = `package main

import (
	"fmt"

	"tidepool"
)

// Attach to {orders, before_insert} and {orders, after_insert}. Tables:
// products(name, price, stock) and orders(product_id, quantity, unit_price,
// total, status), with unit_price, total and status read-only for clients.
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

// reserve runs once the order is stored, in the same transaction.
func reserve(ctx *tidepool.Context, w *tidepool.Write) error {
	qty := number(w.New["quantity"])
	product, err := ctx.DB.First("SELECT stock FROM products WHERE id = ?", w.New["product_id"])
	if err != nil {
		return err
	}
	if _, err := ctx.DB.Update("products", tidepool.Where{"id": w.New["product_id"]}, map[string]any{"stock": number(product["stock"]) - qty}); err != nil {
		return err
	}
	_, err = ctx.DB.Insert("audit", map[string]any{"action": fmt.Sprintf("order %v reserved %v", w.New["id"], qty)})
	return err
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

const notifyTemplate = `package main

import "tidepool"

// Attach to {orders, on_insert}: runs after the order is committed. Set the
// MAILER_KEY secret first.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	res, err := ctx.Fetch("POST", "https://api.mailer.example/send", map[string]any{
		"template": "receipt", "order": w.New["id"], "total": w.New["total"],
	}, map[string]string{"Authorization": "Bearer " + ctx.Env("MAILER_KEY")})
	if err != nil || !res.OK() {
		ctx.Log("receipt not sent for order", w.New["id"], err)
	}
	return nil
}
`
