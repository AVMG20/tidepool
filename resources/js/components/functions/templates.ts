import type { FunctionHook, HookEvent } from '@/types';

export interface FunctionTemplate {
    key: string;
    name: string;
    description: string;
    http: boolean;
    public: boolean;
    /** The hook event this template attaches to (the table is chosen when creating). */
    hookEvent?: HookEvent;
    source: string;
}

export const functionTemplates: FunctionTemplate[] = [
    {
        key: 'http',
        name: 'HTTP endpoint',
        description: 'Answers requests at /functions/v1/{ref}/{slug} and reads the database.',
        http: true,
        public: false,
        source: `package main

import (
	"strings"

	"tidepool"
)

// Handle answers every method on /functions/v1/{ref}/{slug}.
func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	var input struct {
		Name string \`json:"name"\`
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
`,
    },
    {
        key: 'validate',
        name: 'Validation hook',
        description: 'Runs before each insert; rejects bad rows and cleans up the rest.',
        http: false,
        public: false,
        hookEvent: 'before_insert',
        source: `package main

import (
	"strings"

	"tidepool"
)

// Hook runs inside the write's transaction, before the row is stored.
// Return tidepool.Reject to refuse the write; changes to w.New are saved.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if ctx.User.Role == "anon" {
		return tidepool.Reject(401, "sign in first")
	}

	title, _ := w.New["title"].(string)
	title = strings.TrimSpace(title)
	if title == "" {
		return tidepool.Reject(422, "title cannot be empty")
	}
	if len(title) > 200 {
		return tidepool.Reject(422, "title is limited to 200 characters")
	}
	w.New["title"] = title

	if ctx.User.ID != "" {
		w.New["user_id"] = ctx.User.ID
	}
	return nil
}
`,
    },
    {
        key: 'notify',
        name: 'Notify on insert',
        description: 'After each insert, posts a message to Slack with ctx.Fetch.',
        http: false,
        public: false,
        hookEvent: 'after_insert',
        source: `package main

import (
	"fmt"

	"tidepool"
)

// Hook runs after the insert is committed, so it can't reject the write.
// Set the SLACK_WEBHOOK_URL secret on the Functions page.
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	url := ctx.Env("SLACK_WEBHOOK_URL")
	if url == "" {
		ctx.Log("SLACK_WEBHOOK_URL is not set; skipping")
		return nil
	}

	text := fmt.Sprintf("New row in %s: %v", w.Table, w.New["id"])
	res, err := ctx.Fetch("POST", url, map[string]any{"text": text}, nil)
	if err != nil {
		return err
	}
	if !res.OK() {
		ctx.Log("slack answered", res.Status, res.Text())
	}
	return nil
}
`,
    },
    {
        key: 'blank',
        name: 'Empty function',
        description: 'Just a Handle function to start from.',
        http: true,
        public: false,
        source: `package main

import "tidepool"

func Handle(ctx *tidepool.Context, req *tidepool.Request) (any, error) {
	return map[string]any{"ok": true}, nil
}
`,
    },
];

export function hooksFor(t: FunctionTemplate, table: string): FunctionHook[] {
    return t.hookEvent && table ? [{ table, event: t.hookEvent }] : [];
}

/** Parses "7:3: undefined: foo" style positions out of a yaegi or go/parser error. */
export function errorPosition(message: string | null | undefined): { line: number; column: number } | null {
    if (!message) return null;
    const m = /(?:^|[\s:(])(\d+):(\d+)(?=[:\s)])/.exec(message);
    if (!m) return null;
    return { line: Number(m[1]), column: Number(m[2]) };
}
