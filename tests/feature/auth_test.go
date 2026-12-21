package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/db"

	"app/admin"
	"app/database/factories"
	"app/models"
)

func signUp(email, invite string) url.Values {
	return url.Values{
		"name":                  {"Ada"},
		"email":                 {email},
		"password":              {"secret-password"},
		"password_confirmation": {"secret-password"},
		"invite":                {invite},
	}
}

func TestVisitorsCanRegisterWhenRegistrationIsOpen(t *testing.T) {
	client := platform(t)
	if err := admin.SetRegistration(client.Context(), models.RegistrationOpen); err != nil {
		t.Fatal(err)
	}

	client.Get("/register").AssertOK().AssertInertia("Auth/Register").AssertProp("registration", "open")

	client.Post("/register", signUp("Ada@Example.com", "")).AssertRedirect("/projects").AssertAuthenticated()

	client.AssertDatabaseHas("users", db.Values{"email": "ada@example.com", "name": "Ada"})
}

func TestRegistrationNeedsAnInviteByDefault(t *testing.T) {
	client := platform(t)
	inviter := client.Create(factories.User)
	limit := int64(1)
	invite, err := admin.CreateInvite(client.Context(), &inviter, admin.NewInvite{MaxUses: &limit})
	if err != nil {
		t.Fatal(err)
	}

	client.From("/register").Post("/register", signUp("ada@example.com", "")).AssertInvalid("email").AssertGuest()

	client.Get("/register?invite="+invite.Token).AssertOK().AssertProp("registration", "invite").AssertProp("invite.token", invite.Token)
	client.Post("/register", signUp("ada@example.com", invite.Token)).AssertRedirect("/projects").AssertAuthenticated()
	client.AssertDatabaseHas("invites", db.Values{"id": invite.ID, "uses": 1})

	client.Post("/logout", nil)
	client.From("/register").Post("/register", signUp("bob@example.com", invite.Token)).AssertInvalid("email")
}

func TestInvitesCanBeLockedToAnEmail(t *testing.T) {
	client := platform(t)
	inviter := client.Create(factories.User)
	email := "ada@example.com"
	invite, err := admin.CreateInvite(client.Context(), &inviter, admin.NewInvite{Email: &email})
	if err != nil {
		t.Fatal(err)
	}

	client.From("/register").Post("/register", signUp("eve@example.com", invite.Token)).AssertInvalid("email")
	client.Post("/register", signUp("ada@example.com", invite.Token)).AssertRedirect("/projects")
}

func TestClosedRegistrationStillAdmitsAdmins(t *testing.T) {
	client := platform(t, map[string]string{"TIDEPOOL_ADMIN_EMAILS": "boss@example.com"})
	if err := admin.SetRegistration(client.Context(), models.RegistrationClosed); err != nil {
		t.Fatal(err)
	}

	client.From("/register").Post("/register", signUp("ada@example.com", "")).AssertInvalid("email")
	client.Post("/register", signUp("Boss@example.com", "")).AssertRedirect("/projects").AssertAuthenticated()
	client.Get("/projects").AssertProp("auth.user.is_admin", true)
}

func TestRegistrationValidatesInput(t *testing.T) {
	client := platform(t)
	user := client.Create(factories.User)
	if err := admin.SetRegistration(client.Context(), models.RegistrationOpen); err != nil {
		t.Fatal(err)
	}

	client.From("/register").Post("/register", url.Values{
		"name":                  {""},
		"email":                 {user.Email},
		"password":              {"short"},
		"password_confirmation": {"different"},
	}).AssertRedirect("/register").AssertInvalid("name", "email", "password")
}

func TestUsersCanLogInAndOut(t *testing.T) {
	client := platform(t)
	user := client.Create(factories.User)

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).
		AssertRedirect("/projects").
		AssertAuthenticatedAs(&user)

	client.Get("/projects").AssertOK().
		AssertProp("auth.user.email", user.Email).
		AssertProp("auth.user.is_admin", false).
		AssertProp("auth.user.usage.projects", 0).
		AssertProp("auth.user.usage.max_projects", 100)

	client.Post("/logout", nil).AssertRedirect("/").AssertGuest()
}

func TestWrongPasswordsAreRejected(t *testing.T) {
	client := platform(t)
	user := client.Create(factories.User)

	client.From("/login").Post("/login", url.Values{"email": {user.Email}, "password": {"wrong"}}).
		AssertInvalid("email").
		AssertGuest()
}

func TestGuestsAreSentToLogin(t *testing.T) {
	client := platform(t)

	client.Get("/projects").AssertRedirect("/login")
	client.Get("/login").AssertOK().AssertProp("auth.user", nil)
}
