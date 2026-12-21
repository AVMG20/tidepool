package projects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go.laravel.com/model"

	"app/backups"
	"app/models"
	"app/quotas"
	"app/services"
)

// Backups do not count toward the owner's storage quota: automatic ones are
// the install's choice (off by default, set by an admin), and each project
// keeps a bounded number of them (the retention, plus backups.MaxManual
// manual and backups.MaxPreRestore pre-restore ones), so an admin sizes
// their disk for them rather than users running out of room because of them.

// BackupSettings is the install's automatic backup schedule.
type BackupSettings struct {
	Enabled   bool `json:"enabled"`
	Retention int  `json:"retention"` // daily backups kept per project
}

const (
	backupsKey       = "backups"
	DefaultRetention = 7
	MaxRetention     = 90
	backupInterval   = 24 * time.Hour
)

// AutoBackups returns the automatic backup settings: off with a week of
// retention unless an admin changed them.
func AutoBackups(ctx context.Context) BackupSettings {
	s := BackupSettings{Retention: DefaultRetention}
	if row, err := model.Query[models.Setting]().WhereEq("key", backupsKey).First(ctx); err == nil {
		json.Unmarshal([]byte(row.Value), &s)
	}
	if s.Retention < 1 || s.Retention > MaxRetention {
		s.Retention = DefaultRetention
	}
	return s
}

// SetAutoBackups saves the automatic backup settings.
func SetAutoBackups(ctx context.Context, s BackupSettings) error {
	if s.Retention < 1 || s.Retention > MaxRetention {
		return fmt.Errorf("retention must be between 1 and %d days", MaxRetention)
	}
	value, _ := json.Marshal(s)
	row, err := model.Query[models.Setting]().WhereEq("key", backupsKey).First(ctx)
	if err != nil {
		return model.Create(ctx, &models.Setting{Key: backupsKey, Value: string(value)})
	}
	row.Value = string(value)
	return model.Save(ctx, &row)
}

// CreateBackup makes a manual backup of the project's database. Manual
// backups work whether or not automatic ones are on; the oldest go once a
// project has more than backups.MaxManual.
func CreateBackup(ctx context.Context, project *models.Project) (backups.Backup, error) {
	return services.From(ctx).Backups.Create(ctx, project.Ref, backups.Manual, backups.MaxManual)
}

// RestoreBackup replaces the project's database with a backup, after
// backing up the current one, which it returns.
func RestoreBackup(ctx context.Context, project *models.Project, id, source string) (backups.Backup, error) {
	safety, err := services.From(ctx).Backups.Restore(ctx, project.Ref, id, source)
	quotas.Forget(ctx, project.UserID)
	return safety, err
}

// RunAutoBackups backs up every project whose last automatic backup is a
// day old, when automatic backups are on. It runs from a server tick.
func RunAutoBackups(ctx context.Context) error {
	settings := AutoBackups(ctx)
	if !settings.Enabled {
		return nil
	}
	refs, err := model.Query[models.Project]().OrderBy("id").Pluck[string](ctx, "ref")
	if err != nil {
		return err
	}
	store := services.From(ctx).Backups
	var errs []error
	for _, ref := range refs {
		if ctx.Err() != nil {
			break
		}
		// A little slack keeps the daily time from drifting by a tick a day.
		if last, ok := store.Latest(ref, backups.Auto); ok && time.Since(last.CreatedAt) < backupInterval-AutoBackupTick {
			continue
		}
		if _, err := store.Create(ctx, ref, backups.Auto, settings.Retention); err != nil {
			errs = append(errs, fmt.Errorf("back up %s: %w", ref, err))
		}
	}
	return errors.Join(errs...)
}

// AutoBackupTick is how often the server checks for due automatic backups.
const AutoBackupTick = 10 * time.Minute
