package projects

import (
	"context"
	"log/slog"
	"strings"

	"go.laravel.com/model"

	"app/models"
	"app/services"
)

// RenameTableReferences points the project's function hooks and webhook
// table filters at a table's new name. tursodb calls it after a table is
// renamed, through the API, MCP or raw SQL.
func RenameTableReferences(ctx context.Context, ref, from, to string) {
	if err := renameTableReferences(ctx, ref, from, to); err != nil {
		slog.ErrorContext(ctx, "Could not follow a table rename in hooks and webhooks", "project", ref, "from", from, "to", to, "error", err)
	}
}

func renameTableReferences(ctx context.Context, ref, from, to string) error {
	project, err := model.Query[models.Project]().WhereEq("ref", ref).First(ctx)
	if err != nil {
		return nil
	}

	fns, err := model.Query[models.Function]().WhereEq("project_id", project.ID).Get(ctx)
	if err != nil {
		return err
	}
	changed := false
	for i := range fns {
		fn := &fns[i]
		moved := false
		for j, h := range fn.Hooks.V {
			if strings.EqualFold(h.Table, from) {
				fn.Hooks.V[j].Table = to
				moved = true
			}
		}
		if !moved {
			continue
		}
		if err := model.Save(ctx, fn); err != nil {
			return err
		}
		changed = true
	}
	if changed {
		services.From(ctx).Functions.Forget(ref)
	}

	hooks, err := model.Query[models.Webhook]().WhereEq("project_id", project.ID).Get(ctx)
	if err != nil {
		return err
	}
	for i := range hooks {
		if !strings.EqualFold(hooks[i].Table, from) {
			continue
		}
		hooks[i].Table = to
		if err := model.Save(ctx, &hooks[i]); err != nil {
			return err
		}
	}
	return nil
}
