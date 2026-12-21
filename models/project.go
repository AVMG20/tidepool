package models

import (
	"crypto/rand"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Project is one Tidepool project. Its data lives in the Turso database
// <TIDEPOOL_DATA_DIR>/<ref>.db, managed by the tursodb package.
type Project struct {
	model.Model

	ID        int64  `json:"id"`
	UserID    int64  `json:"user_id"`
	Ref       string `json:"ref"`
	Name      string `json:"name"`
	JWTSecret string `json:"-"`
	// Features are the optional dashboard sections switched on for this
	// project (see projects.Features). They never limit the APIs.
	Features  db.JSON[[]string] `json:"features" db:",default"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

const refAlphabet = "abcdefghijklmnopqrstuvwxyz"

// NewRef returns a random 20-letter project reference.
func NewRef() string {
	return randomString(refAlphabet, 20)
}

func randomString(alphabet string, n int) string {
	b := make([]byte, n)
	rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}
