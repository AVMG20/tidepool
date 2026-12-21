package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// GitHub, Google and Discord verify the email addresses they vouch for; a
// custom provider may not, so it starts out untrusted.
func addTrustEmailToOAuthConnections(ctx context.Context) error {
	err := schema.Alter(ctx, "oauth_connections", func(table *schema.Blueprint) {
		table.Boolean("trust_email").Default(true)
	})
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `UPDATE oauth_connections SET trust_email = ? WHERE provider = 'custom'`, false)
	return err
}
