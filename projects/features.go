package projects

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/model"

	"app/endusers"
	"app/models"
	"app/tursodb"
)

// Feature is an optional dashboard section. A new project's sidebar shows
// only the basics (overview, tables, SQL, database, API keys and settings);
// a feature joins it once it is switched on or the project already uses
// it. Features only shape the dashboard: the APIs and MCP tools behind
// them always work.
type Feature struct {
	Key         string `json:"key"`
	Description string `json:"description"`
}

var Features = []Feature{
	{"auth", "End users, sessions and OAuth sign-in"},
	{"storage", "Buckets for files and images"},
	{"functions", "Go functions, hooks, schedules and background jobs"},
	{"realtime", "Live row changes, broadcast and presence over WebSockets"},
	{"webhooks", "Send row changes to other services"},
	{"logs", "Failed requests, function runs, jobs and webhook deliveries"},
	{"docs", "API reference generated from your schema"},
	{"mcp", "Connect an AI agent to this project"},
}

// FeatureState is whether a feature is switched on and whether the project
// already uses it; the dashboard shows it when either holds.
type FeatureState struct {
	Feature
	Enabled bool `json:"enabled"`
	InUse   bool `json:"in_use"`
	Visible bool `json:"visible"`
}

// FeatureStates reports every feature of the project. Usage is only looked
// up for features that are switched off.
func FeatureStates(ctx context.Context, project *models.Project) ([]FeatureState, error) {
	enabled := project.Features.V
	inUse := map[string]bool{}
	checks := []struct {
		key  string
		used func() (bool, error)
	}{
		{"functions", func() (bool, error) {
			return model.Query[models.Function]().WhereEq("project_id", project.ID).Exists(ctx)
		}},
		{"webhooks", func() (bool, error) {
			return model.Query[models.Webhook]().WhereEq("project_id", project.ID).Exists(ctx)
		}},
		{"storage", func() (bool, error) {
			return model.Query[models.Bucket]().WhereEq("project_id", project.ID).Exists(ctx)
		}},
		{"auth", func() (bool, error) { return usesAuth(ctx, project) }},
		// Functions and webhooks write logs, so the logs come with them.
		{"logs", func() (bool, error) {
			if inUse["functions"] || inUse["webhooks"] || slices.Contains(enabled, "functions") || slices.Contains(enabled, "webhooks") {
				return true, nil
			}
			return model.Query[models.RequestLog]().WhereEq("project_id", project.ID).Exists(ctx)
		}},
	}
	for _, c := range checks {
		if slices.Contains(enabled, c.key) {
			continue
		}
		used, err := c.used()
		if err != nil {
			return nil, err
		}
		inUse[c.key] = used
	}

	states := make([]FeatureState, len(Features))
	for i, f := range Features {
		on := slices.Contains(enabled, f.Key)
		states[i] = FeatureState{Feature: f, Enabled: on, InUse: inUse[f.Key], Visible: on || inUse[f.Key]}
	}
	return states, nil
}

func usesAuth(ctx context.Context, project *models.Project) (bool, error) {
	oauth, err := model.Query[models.ProjectOAuthProvider]().WhereEq("project_id", project.ID).WhereEq("enabled", true).Exists(ctx)
	if err != nil || oauth {
		return oauth, err
	}
	db, err := DB(ctx, project)
	if err != nil {
		return false, err
	}
	n, err := endusers.Count(ctx, db)
	return n > 0, err
}

// SetFeatures switches features on (true) or off (false); keys it is not
// given keep their state.
func SetFeatures(ctx context.Context, project *models.Project, changes map[string]bool) error {
	enabled := slices.Clone(project.Features.V)
	for key, on := range changes {
		if !slices.ContainsFunc(Features, func(f Feature) bool { return f.Key == key }) {
			return fmt.Errorf("%w: unknown feature %q (features are %s)", tursodb.ErrInvalid, key, featureKeys())
		}
		enabled = slices.DeleteFunc(enabled, func(k string) bool { return k == key })
		if on {
			enabled = append(enabled, key)
		}
	}
	slices.Sort(enabled)
	project.Features.V = enabled
	return model.Save(ctx, project)
}

func featureKeys() string {
	keys := make([]string, len(Features))
	for i, f := range Features {
		keys[i] = f.Key
	}
	return strings.Join(keys, ", ")
}
