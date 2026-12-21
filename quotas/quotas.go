// Package quotas enforces each user's limits: a storage cap over their
// projects' databases and files combined, and a maximum number of projects.
// Admins may override both per user; TIDEPOOL_DEFAULT_QUOTA_BYTES and
// TIDEPOOL_DEFAULT_MAX_PROJECTS set the defaults.
package quotas

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"go.laravel.com/model"

	"app/models"
	"app/services"
)

var (
	ErrStorage  = errors.New("storage quota exceeded")
	ErrProjects = errors.New("project limit reached")
)

// Usage is what a user uses and may use.
type Usage struct {
	Bytes       int64 `json:"bytes"`
	QuotaBytes  int64 `json:"quota_bytes"`
	Projects    int   `json:"projects"`
	MaxProjects int   `json:"max_projects"`
}

// For returns the user's usage. Storage bytes may be up to
// services.UsageTTL old.
func For(ctx context.Context, user *models.User) (Usage, error) {
	u := Usage{QuotaBytes: QuotaBytes(ctx, user), MaxProjects: MaxProjects(ctx, user)}
	var err error
	if u.Projects, err = model.Query[models.Project]().WhereEq("user_id", user.ID).Count(ctx); err != nil {
		return u, err
	}
	u.Bytes, err = bytesUsed(ctx, user.ID)
	return u, err
}

// QuotaBytes is the user's storage cap.
func QuotaBytes(ctx context.Context, user *models.User) int64 {
	if user.QuotaBytes != nil {
		return *user.QuotaBytes
	}
	return services.From(ctx).Quota.Bytes
}

// MaxProjects is how many projects the user may have.
func MaxProjects(ctx context.Context, user *models.User) int {
	if user.MaxProjects != nil {
		return int(*user.MaxProjects)
	}
	return services.From(ctx).Quota.Projects
}

// CheckProjects fails with ErrProjects when the user may not add a project.
func CheckProjects(ctx context.Context, user *models.User) error {
	n, err := model.Query[models.Project]().WhereEq("user_id", user.ID).Count(ctx)
	if err != nil {
		return err
	}
	if limit := MaxProjects(ctx, user); n >= limit {
		return fmt.Errorf("%w: you can have at most %d projects", ErrProjects, limit)
	}
	return nil
}

// CheckStorage fails with ErrStorage when the project's owner has used up
// their storage, so writes that add data are refused.
func CheckStorage(ctx context.Context, project *models.Project) error {
	owner, err := model.Find[models.User](ctx, project.UserID)
	if err != nil {
		return err
	}
	used, err := bytesUsed(ctx, owner.ID)
	if err != nil {
		return err
	}
	if quota := QuotaBytes(ctx, &owner); used >= quota {
		return fmt.Errorf("%w: %d of %d bytes used", ErrStorage, used, quota)
	}
	return nil
}

// Forget makes the next check measure the user's storage again, such as
// after an upload.
func Forget(ctx context.Context, userID int64) {
	services.From(ctx).Quota.Forget(userID)
}

func bytesUsed(ctx context.Context, userID int64) (int64, error) {
	svc := services.From(ctx)
	if n, ok := svc.Quota.Cached(userID); ok {
		return n, nil
	}

	refs, err := model.Query[models.Project]().WhereEq("user_id", userID).Pluck[string](ctx, "ref")
	if err != nil {
		return 0, err
	}
	var total int64
	for _, ref := range refs {
		total += svc.Objects.Size(ref)
		files, _ := filepath.Glob(svc.Turso.Path(ref) + "*")
		for _, f := range files {
			if info, err := os.Stat(f); err == nil {
				total += info.Size()
			}
		}
	}
	svc.Quota.Remember(userID, total)
	return total, nil
}
