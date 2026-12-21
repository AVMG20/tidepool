/** HTTP function templates. Table hook templates live in components/hooks/templates.ts. */
export interface FunctionTemplate {
    key: string;
    name: string;
    description: string;
    http: boolean;
    public: boolean;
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

/** Starter source for a background function: queued jobs and schedules. */
export const jobTemplate = `package main

import "tidepool"

// Job runs for every job queued with ctx.Queue("{slug}", payload) and for
// every firing of the function's schedules (then job.Schedule is set and
// the payload is null). Returning an error retries the job with backoff.
func Job(ctx *tidepool.Context, job *tidepool.Job) error {
	if job.Schedule != "" {
		ctx.Log("scheduled run", job.Schedule)
		return nil
	}

	var input struct {
		ID int64 \`json:"id"\`
	}
	if err := job.JSON(&input); err != nil {
		return err
	}
	ctx.Log("processing", input.ID, "attempt", job.Attempt, "of", job.MaxAttempts)
	return nil
}
`;

/** Parses "7:3: undefined: foo" style positions out of a yaegi or go/parser error. */
export function errorPosition(message: string | null | undefined): { line: number; column: number } | null {
    if (!message) return null;
    const m = /(?:^|[\s:(])(\d+):(\d+)(?=[:\s)])/.exec(message);
    if (!m) return null;
    return { line: Number(m[1]), column: Number(m[2]) };
}
