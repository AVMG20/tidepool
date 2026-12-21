package objects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/db"

	"app/access"
	"app/models"
	"app/tursodb"
)

// Defaults for a bucket's limits, generous enough that most apps never
// change them. Limits on uploads per minute, objects and bytes apply to end
// users only; the file size limit applies to everyone.
const (
	DefaultFileSizeLimit          = 50 << 20
	DefaultUserUploadsPerMinute   = 60
	DefaultBucketUploadsPerMinute = 1000
	DefaultMaxObjectsPerUser      = 1000
	DefaultMaxUploadBytes         = 512 << 20
)

// ErrLimit is a per-user bucket limit an upload would exceed.
var ErrLimit = errors.New("limit exceeded")

// Limit is an optional limit in a BucketInput: absent keeps the current
// value, null restores the default and 0 removes the limit.
type Limit struct {
	Set   bool
	Value *int64
}

func (l *Limit) UnmarshalJSON(b []byte) error {
	l.Set = true
	if string(b) == "null" {
		l.Value = nil
		return nil
	}
	var n int64
	if err := json.Unmarshal(b, &n); err != nil || n < 0 {
		return fmt.Errorf("a limit must be a whole number of at least 0 (0 for no limit), or null for the default")
	}
	l.Value = &n
	return nil
}

// CanRead reports whether the caller may read the named object of a bucket.
// The service role always may; end users per the bucket's read rule; the
// anon key (which ships in browsers) only public buckets.
func CanRead(p *access.Principal, b models.Bucket, name string) bool {
	if b.ReadAccess == models.AccessPublic {
		return true
	}
	return allows(p, models.ScopeDataRead, b.ReadAccess, name)
}

// CanWrite reports whether the caller may upload, overwrite or delete the
// named object of a bucket.
func CanWrite(p *access.Principal, b models.Bucket, name string) bool {
	return allows(p, models.ScopeDataWrite, b.WriteAccess, name)
}

// CanManageBuckets reports whether the caller may create, change or delete
// buckets. A bucket's rules decide who reaches every file in it, so only the
// service role may, never an anon key, whatever its scopes.
func CanManageBuckets(p *access.Principal) bool {
	return p != nil && p.Role() == models.RoleService && p.Can(models.ScopeDataWrite)
}

// ManageDenial explains why CanManageBuckets refused.
const ManageDenial = "managing buckets needs the service role (a service key, an account token or the dashboard); an anon key can't, whatever its scopes"

func allows(p *access.Principal, scope, rule, name string) bool {
	if p == nil || !hasKey(p) || !p.Can(scope) {
		return false
	}
	switch p.Role() {
	case models.RoleService:
		return true
	case models.RoleAnon:
		return false
	}
	switch rule {
	case models.AccessAuthenticated:
		return true
	case models.AccessOwner:
		return p.EndUser != nil && Owns(p.EndUser.ID, name)
	}
	return false
}

// Owns reports whether an object name is in a user's own folder,
// "{user_id}/...".
func Owns(userID, name string) bool {
	return userID != "" && strings.HasPrefix(name, userID+"/")
}

func hasKey(p *access.Principal) bool {
	return p.User != nil || p.Token != nil || p.EndUser != nil
}

// Denial explains why the caller may not read (write false) or write an
// object of the bucket.
func Denial(p *access.Principal, b models.Bucket, write bool) string {
	rule, verb := b.ReadAccess, "read"
	if write {
		rule, verb = b.WriteAccess, "write"
	}
	switch {
	case p == nil || !hasKey(p):
		return fmt.Sprintf("bucket %q needs an API key to %s: send Authorization: Bearer <key>", b.Name, verb)
	case write && !p.Can(models.ScopeDataWrite):
		return "this key lacks the data:write scope"
	case p.Role() == models.RoleAnon:
		return fmt.Sprintf("the anon key cannot %s bucket %q: sign the user in and use their JWT, or use a service key", verb, b.Name)
	case rule == models.AccessOwner:
		return fmt.Sprintf("bucket %q only lets signed-in users %s files in their own folder: use a path that starts with the user's id, \"{user_id}/...\"", b.Name, verb)
	case rule == models.AccessService:
		return fmt.Sprintf("bucket %q only lets the service role %s files", b.Name, verb)
	}
	return fmt.Sprintf("this key may not %s bucket %q", verb, b.Name)
}

// UserUploadsPerMinute is how many uploads (and, counted apart, deletes) a
// signed-in user may make in the bucket per minute; 0 is no limit.
func UserUploadsPerMinute(b models.Bucket) int {
	return int(limitOr(b.UserUploadsPerMinute, DefaultUserUploadsPerMinute))
}

// BucketUploadsPerMinute is how many uploads (and, counted apart, deletes)
// all end users together may make in the bucket per minute; 0 is no limit.
func BucketUploadsPerMinute(b models.Bucket) int {
	return int(limitOr(b.BucketUploadsPerMinute, DefaultBucketUploadsPerMinute))
}

// MaxFileSize is the largest file the bucket takes: its own limit (or the
// default), never more than the install's ceiling.
func (s *Store) MaxFileSize(b models.Bucket) int64 {
	limit := limitOr(b.FileSizeLimit, DefaultFileSizeLimit)
	if limit == 0 {
		return s.MaxUpload
	}
	return min(limit, s.MaxUpload)
}

func limitOr(v *int64, fallback int64) int64 {
	if v == nil {
		return fallback
	}
	return *v
}

func applyAccess(b *models.Bucket, in BucketInput) error {
	if in.Public != nil {
		switch {
		case *in.Public:
			b.ReadAccess = models.AccessPublic
		case b.ReadAccess == models.AccessPublic || b.ReadAccess == "":
			b.ReadAccess = models.AccessOwner
		}
	}
	if in.ReadAccess != nil {
		if !slices.Contains(models.ReadAccessRules, *in.ReadAccess) {
			return fmt.Errorf("%w: read_access must be one of %s", tursodb.ErrInvalid, strings.Join(models.ReadAccessRules, ", "))
		}
		b.ReadAccess = *in.ReadAccess
	}
	if in.WriteAccess != nil {
		if !slices.Contains(models.WriteAccessRules, *in.WriteAccess) {
			return fmt.Errorf("%w: write_access must be one of %s", tursodb.ErrInvalid, strings.Join(models.WriteAccessRules, ", "))
		}
		b.WriteAccess = *in.WriteAccess
	}
	b.Public = b.ReadAccess == models.AccessPublic

	for _, l := range []struct {
		in    Limit
		field **int64
	}{
		{in.FileSizeLimit, &b.FileSizeLimit},
		{in.UserUploadsPerMinute, &b.UserUploadsPerMinute},
		{in.BucketUploadsPerMinute, &b.BucketUploadsPerMinute},
		{in.MaxObjectsPerUser, &b.MaxObjectsPerUser},
		{in.MaxBytesPerUser, &b.MaxBytesPerUser},
	} {
		if l.in.Set {
			*l.field = l.in.Value
		}
	}
	return nil
}

// checkUserLimits refuses an upload that would take a user past the
// bucket's files or bytes per user. Replacing one of the user's own files
// only counts its change in size; any other file becomes theirs, so it
// counts in full.
func checkUserLimits(ctx context.Context, b models.Bucket, userID string, previous *models.StorageObject, size int64) error {
	owned := func() *db.Query {
		return db.Table("storage_objects").WhereEq("bucket_id", b.ID).WhereEq("owner_id", userID)
	}
	own := previous != nil && previous.OwnerID != nil && *previous.OwnerID == userID

	if limit := limitOr(b.MaxObjectsPerUser, DefaultMaxObjectsPerUser); limit > 0 && !own {
		n, err := owned().Count(ctx)
		if err != nil {
			return err
		}
		if int64(n) >= limit {
			return fmt.Errorf("%w: bucket %q allows %d files per user", ErrLimit, b.Name, limit)
		}
	}

	if limit := limitOr(b.MaxBytesPerUser, 0); limit > 0 {
		used, err := owned().Sum[int64](ctx, "size")
		if err != nil {
			return err
		}
		if own {
			used -= previous.Size
		}
		if used+size > limit {
			return fmt.Errorf("%w: bucket %q allows %d bytes per user, and this file would bring you to %d", ErrLimit, b.Name, limit, used+size)
		}
	}
	return nil
}

func formatBytes(n int64) string {
	switch {
	case n >= 1<<30 && n%(1<<30) == 0:
		return fmt.Sprintf("%d GB", n>>30)
	case n >= 1<<20:
		return fmt.Sprintf("%.4g MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.4g KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}
