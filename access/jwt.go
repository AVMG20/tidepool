package access

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"app/models"
)

// SignJWT issues an HS256 JWT signed with the project's secret. Claims
// should hold sub, email and role ("authenticated" for end users, "service"
// for short-lived dashboard tokens); exp is set from ttl.
func SignJWT(project *models.Project, claims map[string]any, ttl time.Duration) (string, error) {
	c := map[string]any{}
	for k, v := range claims {
		c[k] = v
	}
	now := time.Now()
	c["iat"] = now.Unix()
	c["exp"] = now.Add(ttl).Unix()
	c["ref"] = project.Ref
	if _, ok := c["role"]; !ok {
		c["role"] = "authenticated"
	}

	header, _ := json.Marshal(map[string]string{"alg": "HS256", "typ": "JWT"})
	payload, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	unsigned := b64(header) + "." + b64(payload)
	return unsigned + "." + b64(sign(project.JWTSecret, unsigned)), nil
}

// VerifyJWT checks a token signed by SignJWT for this project.
func VerifyJWT(project *models.Project, token string) (*EndUser, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("malformed jwt")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(sig, sign(project.JWTSecret, parts[0]+"."+parts[1])) {
		return nil, errors.New("bad signature")
	}
	var header struct {
		Alg string `json:"alg"`
	}
	if raw, err := base64.RawURLEncoding.DecodeString(parts[0]); err != nil || json.Unmarshal(raw, &header) != nil || header.Alg != "HS256" {
		return nil, errors.New("jwt must use HS256")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, err
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		return nil, err
	}
	if exp, ok := claims["exp"].(float64); !ok || time.Now().Unix() > int64(exp) {
		return nil, errors.New("jwt expired")
	}
	if claims["ref"] != project.Ref {
		return nil, errors.New("jwt is for another project")
	}

	role, _ := claims["role"].(string)
	if role != models.RoleService {
		role = "authenticated"
	}
	email, _ := claims["email"].(string)
	return &EndUser{ID: fmt.Sprint(claims["sub"]), Email: email, Role: role, Claims: claims}, nil
}

func sign(secret, data string) []byte {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(data))
	return m.Sum(nil)
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
