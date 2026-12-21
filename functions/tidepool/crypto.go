package tidepool

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

const cipherVersion = "v1."

// Encrypt seals plaintext with AES-256-GCM under the project's own key. The
// result ("v1." and base64url) is safe to store in a text column; only
// Decrypt in the same project opens it.
func (c *Context) Encrypt(plaintext string) (string, error) {
	aead, err := c.aead()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	rand.Read(nonce)
	sealed := aead.Seal(nonce, nonce, []byte(plaintext), []byte(cipherVersion))
	return cipherVersion + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// Decrypt opens a value from Encrypt. It fails when the value was changed,
// cut short, or encrypted by another project.
func (c *Context) Decrypt(ciphertext string) (string, error) {
	aead, err := c.aead()
	if err != nil {
		return "", err
	}
	encoded, ok := strings.CutPrefix(ciphertext, cipherVersion)
	if !ok {
		return "", errors.New("decrypt: not a value from ctx.Encrypt (it must start with \"v1.\")")
	}
	sealed, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(sealed) < aead.NonceSize()+aead.Overhead() {
		return "", errors.New("decrypt: the value is corrupted or cut short")
	}
	nonce, body := sealed[:aead.NonceSize()], sealed[aead.NonceSize():]
	plain, err := aead.Open(nil, nonce, body, []byte(cipherVersion))
	if err != nil {
		return "", errors.New("decrypt: the value was tampered with or encrypted by another project")
	}
	return string(plain), nil
}

func (c *Context) aead() (cipher.AEAD, error) {
	if len(c.key) != 32 {
		return nil, errors.New("encryption is not available: the server has no APP_KEY")
	}
	block, err := aes.NewCipher(c.key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Hash returns the hex SHA-256 of data.
func Hash(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}

// HMAC returns the hex HMAC-SHA256 of data keyed with key, such as for
// checking a webhook's signature.
func HMAC(key, data string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(data))
	return hex.EncodeToString(m.Sum(nil))
}

// Equal compares two secrets in constant time.
func Equal(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// HashPassword returns a bcrypt hash of password for storing.
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

// CheckPassword reports whether password matches a hash from HashPassword.
func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// RandomToken returns n random bytes (32 when n is not 1-1024) as base64url
// text, for API keys, invite codes and the like.
func RandomToken(n int) string {
	if n < 1 || n > 1024 {
		n = 32
	}
	return base64.RawURLEncoding.EncodeToString(randomBytes(n))
}

// UUID returns a random (version 4) UUID.
func UUID() string {
	return uuid.NewString()
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}
