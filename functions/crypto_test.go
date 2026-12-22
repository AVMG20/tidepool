package functions

import (
	"context"
	"strings"
	"testing"

	"app/functions/tidepool"
)

// seal runs Handle in the sandbox as a function of project ref and returns
// what it answers.
func seal(t *testing.T, ref, body string) (any, error) {
	t.Helper()
	p, err := compile(handler(body))
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	ctx := context.Background()
	c := tidepool.NewContext(tidepool.Options{Ctx: ctx, Project: ref, Key: ProjectKey("base64:test-app-key", ref)})
	value, err, _ := p.call(ctx, entryHandle, slot{ctx: c, req: &tidepool.Request{}})
	return value, err
}

func TestEncryptedValuesOnlyOpenInTheirProject(t *testing.T) {
	sealed, err := seal(t, "alpha", `return ctx.Encrypt("card 4242")`)
	if err != nil {
		t.Fatal(err)
	}
	text := sealed.(string)
	if !strings.HasPrefix(text, "v1.") || strings.Contains(text, "4242") {
		t.Fatalf("want an opaque v1. value, got %q", text)
	}
	again, _ := seal(t, "alpha", `return ctx.Encrypt("card 4242")`)
	if again == sealed {
		t.Fatal("each encryption should use a fresh nonce")
	}

	open := func(ref, value string) (any, error) {
		return seal(t, ref, `return ctx.Decrypt(`+"`"+value+"`"+`)`)
	}
	if plain, err := open("alpha", text); err != nil || plain != "card 4242" {
		t.Fatalf("want the round trip, got %v, %v", plain, err)
	}

	mid := len(text) / 2
	flipped := text[:mid] + map[bool]string{true: "A", false: "B"}[text[mid] != 'A'] + text[mid+1:]
	if _, err := open("alpha", flipped); err == nil || !strings.Contains(err.Error(), "tampered") {
		t.Fatalf("a changed value must not open, got %v", err)
	}
	if _, err := open("beta", text); err == nil || !strings.Contains(err.Error(), "another project") {
		t.Fatalf("another project must not open it, got %v", err)
	}
	if _, err := open("alpha", "plain text"); err == nil || !strings.Contains(err.Error(), "v1.") {
		t.Fatalf("want a clear error for a value that was never encrypted, got %v", err)
	}
	if _, err := open("alpha", "v1.abc"); err == nil || !strings.Contains(err.Error(), "cut short") {
		t.Fatalf("want a clear error for a truncated value, got %v", err)
	}

	c := tidepool.NewContext(tidepool.Options{})
	if _, err := c.Encrypt("x"); err == nil || !strings.Contains(err.Error(), "APP_KEY") {
		t.Fatalf("without a key encryption must fail, got %v", err)
	}
}

func TestSecurityHelpersRunInTheSandbox(t *testing.T) {
	value, err := seal(t, "alpha", `
	hash, err := tidepool.HashPassword("hunter2")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"hash":      tidepool.Hash("abc"),
		"hmac":      tidepool.HMAC("key", "The quick brown fox jumps over the lazy dog"),
		"equal":     tidepool.Equal("a", "a") && !tidepool.Equal("a", "b"),
		"password":  tidepool.CheckPassword(hash, "hunter2") && !tidepool.CheckPassword(hash, "hunter3"),
		"token":     tidepool.RandomToken(16),
		"uuid":      tidepool.UUID(),
	}, nil`)
	if err != nil {
		t.Fatal(err)
	}
	got := value.(map[string]any)
	if got["hash"] != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("Hash: %v", got["hash"])
	}
	if got["hmac"] != "f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8" {
		t.Errorf("HMAC: %v", got["hmac"])
	}
	if got["equal"] != true || got["password"] != true {
		t.Errorf("Equal and CheckPassword: %v", got)
	}
	if token := got["token"].(string); len(token) != 22 || token == tidepool.RandomToken(16) {
		t.Errorf("RandomToken(16) should be 22 random base64url characters, got %q", token)
	}
	if id := got["uuid"].(string); len(id) != 36 || id[14] != '4' {
		t.Errorf("UUID: %q", id)
	}
}
