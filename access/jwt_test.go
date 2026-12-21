package access

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"app/models"
)

func TestJWTsAreCheckedForSignatureAlgorithmExpiryAndProject(t *testing.T) {
	project := &models.Project{Ref: "proj001", JWTSecret: "secret-a"}
	token, err := SignJWT(project, map[string]any{"sub": "u1"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if u, err := VerifyJWT(project, token); err != nil || u.ID != "u1" || u.Role != "authenticated" {
		t.Fatalf("a valid token was refused: %v %+v", err, u)
	}

	other := &models.Project{Ref: "proj002", JWTSecret: "secret-a"}
	if _, err := VerifyJWT(other, token); err == nil {
		t.Error("a token for another project was accepted")
	}
	if _, err := VerifyJWT(&models.Project{Ref: "proj001", JWTSecret: "secret-b"}, token); err == nil {
		t.Error("a token signed with another secret was accepted")
	}
	expired, _ := SignJWT(project, map[string]any{"sub": "u1"}, -time.Minute)
	if _, err := VerifyJWT(project, expired); err == nil {
		t.Error("an expired token was accepted")
	}

	parts := strings.Split(token, ".")
	none := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	unsigned := none + "." + parts[1]
	forged := unsigned + "." + base64.RawURLEncoding.EncodeToString(sign(project.JWTSecret, unsigned))
	if _, err := VerifyJWT(project, forged); err == nil {
		t.Error("a token with alg none was accepted")
	}
}
