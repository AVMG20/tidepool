package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addTestsToFunctions(ctx context.Context) error {
	return schema.Alter(ctx, "functions", func(table *schema.Blueprint) {
		table.Text("tests").Default("")
	})
}
