import type { HookEvent } from '@/types';

/**
 * before: in the transaction, before the row is written.
 * after:  in the same transaction, after the row is written.
 * on:     asynchronously after commit.
 */
export type HookPhase = 'before' | 'after' | 'on';
export type HookOp = 'insert' | 'update' | 'delete';

export const HOOK_PHASES: HookPhase[] = ['before', 'after', 'on'];
export const HOOK_OPS: HookOp[] = ['insert', 'update', 'delete'];

export interface PhaseInfo {
    phase: HookPhase;
    title: string;
    /** When it runs. */
    when: string;
    /** What a hook can do there. */
    can: string;
}

export const PHASE_INFO: Record<HookPhase, PhaseInfo> = {
    before: {
        phase: 'before',
        title: 'Before',
        when: 'In the transaction, before the row is written',
        can: 'Validate or enrich w.New. Reject stops the write.',
    },
    after: {
        phase: 'after',
        title: 'After',
        when: 'In the same transaction, after the row is written',
        can: 'Sees the new id. Write other tables atomically; Reject rolls everything back.',
    },
    on: {
        phase: 'on',
        title: 'On',
        when: 'After commit, asynchronously',
        can: 'Send emails or call APIs. Best-effort; cannot reject.',
    },
};

const OP_LABEL: Record<HookOp, string> = { insert: 'insert', update: 'update', delete: 'delete' };

export function eventFor(phase: HookPhase, op: HookOp): HookEvent {
    return `${phase}_${op}` as HookEvent;
}

export function parseEvent(event: string): { phase: HookPhase; op: HookOp } | null {
    const m = /^(before|after|on)_(insert|update|delete)$/.exec(event);
    return m ? { phase: m[1] as HookPhase, op: m[2] as HookOp } : null;
}

export function eventLabel(event: string): string {
    const p = parseEvent(event);
    if (!p) return event;
    return `${PHASE_INFO[p.phase].title} ${OP_LABEL[p.op]}`;
}

/** Short guidance for one slot of the lifecycle. */
export function eventSummary(event: HookEvent): string {
    const p = parseEvent(event)!;
    const examples: Record<HookEvent, string> = {
        before_insert: 'Validate the new row and fill in values, such as a price looked up from another table.',
        before_update: 'Compare w.Old with w.New and refuse changes that break a rule.',
        before_delete: 'Inspect w.Old and refuse deleting rows that must stay.',
        after_insert: 'Write related rows, such as decrementing stock, in the same transaction.',
        after_update: 'Keep other tables in step, such as an audit log, atomically.',
        after_delete: 'Clean up or restore related rows atomically.',
        on_insert: 'Send a confirmation email or call a webhook.',
        on_update: 'Notify another service that the row changed.',
        on_delete: 'Tell an external system the row is gone.',
    };
    return examples[event] ?? PHASE_INFO[p.phase].can;
}

/** A slug such as `orders-before-insert` (or `all-tables-on-delete` for "*"). */
export function hookSlug(table: string, event: string): string {
    const base = table === '*' ? 'all-tables' : table.toLowerCase().replace(/[^a-z0-9_-]+/g, '-');
    return `${base}-${event.replace('_', '-')}`.replace(/^[^a-z0-9]+/, '').slice(0, 63);
}

function tableLabel(table: string): string {
    return table === '*' ? 'every table' : table;
}

/** A short description for a new hook function. */
export function hookDescription(table: string, event: HookEvent): string {
    const t = tableLabel(table);
    const p = parseEvent(event)!;
    if (p.phase === 'before') {
        return p.op === 'insert'
            ? `Validates and enriches new rows in ${t}`
            : p.op === 'update'
              ? `Guards updates to ${t}`
              : `Decides which rows in ${t} may be deleted`;
    }
    if (p.phase === 'after') return `Updates related tables when ${t} rows are ${p.op}d`;
    return `Notifies other services when ${t} rows are ${p.op}d`;
}

/**
 * Go starter source for a hook. The examples use a small webshop (products
 * and orders); adapt the column names to your table. Only the SDK from
 * functions/reference.md is used: w.Op/Table/New/Old, ctx.User, ctx.DB.First,
 * ctx.DB.Exec, ctx.Env, ctx.Log, ctx.Fetch and tidepool.Reject.
 */
export function hookTemplate(table: string, event: HookEvent): string {
    const t = tableLabel(table);
    switch (event) {
        case 'before_insert':
            return `package main

import (
	"strings"

	"tidepool"
)

// Hook runs before each insert into ${t}, inside the write's transaction.
// Changes to w.New are saved; returning an error rejects the insert.
// It only touches columns that are present, so it is safe on any table.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	// Trim a title and refuse an empty one (skipped when there is no title).
	if title, ok := w.New["title"].(string); ok {
		title = strings.TrimSpace(title)
		if title == "" {
			return tidepool.Reject(422, "title cannot be empty")
		}
		w.New["title"] = title
	}

	// Example for a webshop orders table: copy the product's current price
	// onto the order, so clients can't choose their own price. Make
	// unit_price read-only for clients in the column settings.
	//
	//	product, err := ctx.DB.First("SELECT price, active FROM products WHERE id = ?", w.New["product_id"])
	//	if err != nil {
	//		return err
	//	}
	//	if product == nil || product["active"] != int64(1) {
	//		return tidepool.Reject(422, "this product is not for sale")
	//	}
	//	w.New["unit_price"] = product["price"]
	return nil
}
`;
        case 'before_update':
            return `package main

import (
	"fmt"

	"tidepool"
)

// Hook runs before each update of ${t}, inside the write's transaction.
// w.Old is the current row; w.New holds only the columns being changed.
// It only checks columns that are present, so it is safe on any table.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	// A row keeps its owner (skipped when there is no user_id column).
	// Values are compared as text: JSON numbers arrive as float64, stored ones as int64.
	if owner, changing := w.New["user_id"]; changing && w.Old["user_id"] != nil &&
		fmt.Sprint(owner) != fmt.Sprint(w.Old["user_id"]) {
		return tidepool.Reject(403, "user_id cannot be changed")
	}

	// Example for orders: shipped orders keep their status.
	//
	//	if w.Old["status"] == "shipped" && w.New["status"] != nil && w.New["status"] != "shipped" {
	//		return tidepool.Reject(409, "shipped orders cannot change status")
	//	}
	return nil
}
`;
        case 'before_delete':
            return `package main

import "tidepool"

// Hook runs before each delete from ${t}, inside the write's transaction.
// w.Old is the row about to be deleted; w.New is nil.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if ctx.User.Role == "service" {
		return nil // the dashboard and service keys may delete anything
	}
	// Keep published rows (skipped when there is no status column).
	if status, _ := w.Old["status"].(string); status == "published" {
		return tidepool.Reject(409, "unpublish this row before deleting it")
	}
	return nil
}
`;
        case 'after_insert':
            return `package main

import "tidepool"

// Hook runs after each insert into ${t}, in the SAME transaction: the row is
// written (w.New has its id and defaults) but not committed yet. Writes made
// here commit or roll back together with the insert; Reject undoes both.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	ctx.Log("inserted into", w.Table, "id", w.New["id"])

	// Example for a webshop orders table: take the quantity out of stock.
	//
	//	n, err := ctx.DB.Exec(
	//		"UPDATE products SET stock = stock - ? WHERE id = ? AND stock >= ?",
	//		w.New["quantity"], w.New["product_id"], w.New["quantity"],
	//	)
	//	if err != nil {
	//		return err
	//	}
	//	if n == 0 {
	//		return tidepool.Reject(409, "not enough stock")
	//	}
	return nil
}
`;
        case 'after_update':
            return `package main

import "tidepool"

// Hook runs after each update of ${t}, in the SAME transaction. Use it to
// keep other tables in step; an error rolls the update back too.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	changed := []string{}
	for column := range w.New {
		changed = append(changed, column)
	}
	ctx.Log("updated", w.Table, "id", w.Old["id"], "columns", changed)

	// Example: record every change in an audit_log table
	// (table_name text, row_id text, changes json, actor text).
	// Add "encoding/json" to the imports first.
	//
	//	changes, _ := json.Marshal(w.New)
	//	_, err := ctx.DB.Exec(
	//		"INSERT INTO audit_log (table_name, row_id, changes, actor) VALUES (?, ?, ?, ?)",
	//		w.Table, w.Old["id"], string(changes), ctx.User.ID,
	//	)
	//	return err
	return nil
}
`;
        case 'after_delete':
            return `package main

import "tidepool"

// Hook runs after each delete from ${t}, in the SAME transaction. w.Old is
// the deleted row.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	ctx.Log("deleted from", w.Table, "id", w.Old["id"])

	// Example for orders: put the reserved stock back.
	//
	//	_, err := ctx.DB.Exec(
	//		"UPDATE products SET stock = stock + ? WHERE id = ?",
	//		w.Old["quantity"], w.Old["product_id"],
	//	)
	//	return err
	return nil
}
`;
        case 'on_insert':
        case 'on_update':
        case 'on_delete': {
            const op = event.replace('on_', '');
            const row = event === 'on_delete' ? 'w.Old' : 'w.New';
            const done = op === 'insert' ? 'created' : op === 'update' ? 'updated' : 'deleted';
            return `package main

import (
	"fmt"

	"tidepool"
)

// Hook runs after each ${op} on ${t} is committed, outside the request and
// best-effort: it can't change or reject the write. Use it for emails and
// calls to other services.
//
// Set the NOTIFY_URL secret on the Functions page (a Slack or Discord
// webhook, or your email provider's API).
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	url := ctx.Env("NOTIFY_URL")
	if url == "" {
		ctx.Log("NOTIFY_URL is not set; skipping")
		return nil
	}
	text := fmt.Sprintf("%s: row %v ${done}", w.Table, ${row}["id"])
	res, err := ctx.Fetch("POST", url, map[string]any{"text": text}, nil)
	if err != nil {
		return err
	}
	if !res.OK() {
		ctx.Log("notify failed", res.Status, res.Text())
	}
	return nil
}
`;
        }
    }
}
