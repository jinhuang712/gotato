package accounts

import (
	"encoding/json"
	"testing"
	"time"
)

// The claims of an ID token pass only with the issuer, an audience that
// holds the client, an expiry not past, an issue time, an account and the
// attempt's nonce.
func TestIDTokenClaimsAreChecked(t *testing.T) {
	now := time.Now()
	future, past, issued := float64(now.Add(time.Hour).Unix()), float64(now.Add(-time.Hour).Unix()), float64(now.Unix())
	want := idWants{client: "client", nonce: "n"}
	good := idClaims{Issuer: "https://issuer.test", Audience: json.RawMessage(`"client"`), Subject: "user", Expiry: &future, IssuedAt: &issued, Nonce: "n"}
	if !good.valid("https://issuer.test", want, now) {
		t.Fatal("good claims are refused")
	}
	listed := good
	listed.Audience = json.RawMessage(`["other","client"]`)
	if !listed.valid("https://issuer.test", want, now) {
		t.Error("an audience list that holds the client is refused")
	}
	for name, edit := range map[string]func(*idClaims){
		"issuer":    func(c *idClaims) { c.Issuer = "https://other.test" },
		"audience":  func(c *idClaims) { c.Audience = json.RawMessage(`"other"`) },
		"expired":   func(c *idClaims) { c.Expiry = &past },
		"no expiry": func(c *idClaims) { c.Expiry = nil },
		"no iat":    func(c *idClaims) { c.IssuedAt = nil },
		"subject":   func(c *idClaims) { c.Subject = " " },
		"nonce":     func(c *idClaims) { c.Nonce = "m" },
	} {
		c := good
		edit(&c)
		if c.valid("https://issuer.test", want, now) {
			t.Errorf("%s: wrong claims pass", name)
		}
	}
}
