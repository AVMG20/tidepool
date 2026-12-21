package feature_test

import (
	"errors"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/admin"
	"app/database/factories"
	"app/models"
)

var admins = map[string]string{"TIDEPOOL_ADMIN_EMAILS": "boss@example.com, other@example.com"}

func TestOnlyAdminsSeeTheAdminPage(t *testing.T) {
	client := platform(t, admins)
	boss := client.Create(factories.User, func(u *models.User) { u.Email = "boss@example.com" })
	user := client.Create(factories.User)

	client.Get("/admin").AssertRedirect("/login")
	client.ActingAs(&user).Get("/admin").AssertForbidden()
	client.ActingAs(&user).PutJSON("/admin/settings", map[string]any{"registration": "open"}).AssertForbidden()

	client.ActingAs(&boss).Get("/admin").AssertOK().
		AssertProp("settings.registration", "invite").
		AssertPropCount("users", 2).
		AssertProp("users.0.is_admin", true).
		AssertProp("users.1.is_admin", false).
		AssertProp("users.1.max_projects", 100).
		AssertPropCount("invites", 0)
}

func TestAdminsChangeTheRegistrationMode(t *testing.T) {
	client := platform(t, admins)
	boss := client.Create(factories.User, func(u *models.User) { u.Email = "boss@example.com" })

	client.ActingAs(&boss).PutJSON("/admin/settings", map[string]any{"registration": "closed"}).AssertOK().AssertJSONPath("registration", "closed")
	client.ActingAs(&boss).PutJSON("/admin/settings", map[string]any{"registration": "sometimes"}).AssertUnprocessable()

	if mode := admin.Registration(client.Context()); mode != models.RegistrationClosed {
		t.Fatalf("registration is %q, want closed", mode)
	}
}

func TestAdminsCreateAndRevokeInvites(t *testing.T) {
	client := platform(t, admins)
	boss := client.Create(factories.User, func(u *models.User) { u.Email = "boss@example.com" })

	res := client.ActingAs(&boss).PostJSON("/admin/invites", map[string]any{"email": "Ada@Example.com", "max_uses": 2, "expires_in_days": 7}).
		AssertCreated().
		AssertJSONPath("email", "ada@example.com").
		AssertJSONPath("max_uses", 2).
		AssertJSONPath("uses", 0)
	invite := res.JSON[admin.InviteView]()
	if !strings.HasSuffix(invite.URL, "/register?invite="+invite.Token) || invite.ExpiresAt == nil {
		t.Fatalf("unexpected invite %+v", invite)
	}
	client.ActingAs(&boss).PostJSON("/admin/invites", map[string]any{"max_uses": 0}).AssertUnprocessable()

	client.ActingAs(&boss).Get("/admin").AssertPropCount("invites", 1).AssertProp("invites.0.url", invite.URL)
	client.ActingAs(&boss).DeleteJSON("/admin/invites/" + itoa(invite.ID)).AssertNoContent()
	client.AssertDatabaseMissing("invites", db.Values{"id": invite.ID})
}

func TestAdminsSetQuotasAndRemoveUsers(t *testing.T) {
	client := platform(t, admins)
	boss := client.Create(factories.User, func(u *models.User) { u.Email = "boss@example.com" })
	f := newProject(t, client)

	client.ActingAs(&boss).PatchJSON("/admin/users/"+itoa(f.user.ID), map[string]any{"quota_bytes": 1024, "max_projects": 3}).AssertOK().
		AssertJSONPath("quota_bytes", 1024).
		AssertJSONPath("max_projects", 3).
		AssertJSONPath("projects", 1)
	client.Refresh(&f.user)
	client.ActingAs(&f.user).Get("/projects").AssertProp("auth.user.usage.quota_bytes", 1024).AssertProp("auth.user.usage.max_projects", 3)

	client.ActingAs(&boss).PatchJSON("/admin/users/"+itoa(f.user.ID), map[string]any{"quota_bytes": nil}).AssertOK().AssertJSONPath("quota_bytes", 5<<30).AssertJSONPath("max_projects", 3)
	client.ActingAs(&boss).PatchJSON("/admin/users/"+itoa(f.user.ID), map[string]any{"max_projects": -1}).AssertUnprocessable()

	client.ActingAs(&boss).DeleteJSON("/admin/users/" + itoa(boss.ID)).AssertUnprocessable()
	client.ActingAs(&boss).DeleteJSON("/admin/users/" + itoa(f.user.ID)).AssertNoContent()
	client.AssertDatabaseMissing("users", db.Values{"id": f.user.ID})
	client.AssertDatabaseMissing("projects", db.Values{"id": f.project.ID})
}

func TestAnInviteIsNotRedeemedPastItsLastUse(t *testing.T) {
	client := platform(t, admins)
	uses := int64(1)
	invite := models.Invite{Token: "one-use", MaxUses: &uses}
	if err := model.Create(client.Context(), &invite); err != nil {
		t.Fatal(err)
	}
	if err := admin.Redeem(client.Context(), &invite); err != nil {
		t.Fatal(err)
	}
	// A sign-up that checked the invite before the use above was counted.
	if err := admin.Redeem(client.Context(), &invite); !errors.Is(err, admin.ErrInvite) {
		t.Fatalf("second redeem = %v, want ErrInvite", err)
	}
}
