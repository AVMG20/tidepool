package registrations

import (
	"context"
	"errors"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/admin"
	"app/models"
)

type SignUp struct {
	Name     string `json:"name"`
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
	Invite   string `json:"invite"`
}

func (f *SignUp) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255), model.Unique[models.User]()),
		rule.Field(&f.Password, rule.Required, rule.Min(8), hash.Password, rule.Confirmed),
	)
}

// Create shows the form with the registration mode and, for an
// ?invite=<token> link that is still valid, the invite.
func Create(r *web.Request) *web.Response {
	var invite any
	if inv, err := admin.Invite(r, r.URL.Query().Get("invite"), ""); err == nil {
		invite = map[string]any{"token": inv.Token, "email": inv.Email}
	}

	return inertia.Render("Auth/Register", inertia.Props{"registration": admin.Registration(r), "invite": invite})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[SignUp]()
	if err != nil {
		return web.Fail(err)
	}
	invite, err := admin.CanRegister(r, form.Email, form.Invite)
	if err != nil {
		return web.Invalid("email", err.Error())
	}

	hashed, err := hash.Make(r, form.Password)
	if err != nil {
		return web.Fail(err)
	}

	user := models.User{Name: form.Name, Email: form.Email, Password: hashed}
	err = db.Transaction(r, func(ctx context.Context) error {
		if invite != nil {
			if err := admin.Redeem(ctx, invite); err != nil {
				return err
			}
		}
		return model.Create(ctx, &user)
	})
	if errors.Is(err, admin.ErrInvite) {
		return web.Invalid("email", err.Error())
	}
	if err != nil {
		return web.Fail(err)
	}

	if err := event.Dispatch(r, auth.Registered[models.User]{User: user}); err != nil {
		return web.Fail(err)
	}

	if err := auth.Login(r, &user, false); err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/projects")
}
