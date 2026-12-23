package accounts

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"slices"
	"strings"
	"time"
)

// clockLeeway is how far the clocks of this machine and the issuer may
// differ when an ID token's expiry is checked.
const clockLeeway = 5 * time.Second

// jwtParts is the parts of a signed JWT: header, claims and signature.
const jwtParts = 3

// The limits of a JWKS key the ID token is checked with.
const (
	minRSABits      = 2048
	maxExponentSize = 4
	minExponent     = 3
)

// identity is what a verified ID token says of the account.
type identity struct {
	subject, email string
}

// idWants is what an ID token must name to be of an attempt: the client issued
// to it and its nonce.
type idWants struct{ client, nonce string }

// idClaims are the claims of an ID token that are checked or kept.
type idClaims struct {
	Issuer   string          `json:"iss"`
	Audience json.RawMessage `json:"aud"`
	Subject  string          `json:"sub"`
	Expiry   *float64        `json:"exp"`
	IssuedAt *float64        `json:"iat"`
	Nonce    string          `json:"nonce"`
	Email    string          `json:"email"`
}

// audiences are the audiences of the claims, written as one string or a
// list.
func (c idClaims) audiences() []string {
	var one string
	if json.Unmarshal(c.Audience, &one) == nil {
		return []string{one}
	}
	var many []string
	_ = json.Unmarshal(c.Audience, &many)
	return many
}

// verify checks an ID token as Sign in with ChatGPT asks: its RS256
// signature against the issuer's JWKS, its issuer, its audience against the
// issued client ID, its expiry and the nonce of the attempt, and returns the
// account it names.
func (o openAI) verify(ctx context.Context, raw string, want idWants) (identity, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != jwtParts {
		return identity{}, errBadIDToken
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if decodeSegment(parts[0], &header) != nil || header.Alg != "RS256" || strings.TrimSpace(header.Kid) == "" {
		return identity{}, errBadIDToken
	}
	keys, err := o.signingKeys(ctx)
	if err != nil {
		return identity{}, err
	}
	key, ok := keyOf(keys, header.Kid)
	if !ok {
		return identity{}, errBadIDToken
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return identity{}, errBadIDToken
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	// [SECURITY] the claims are trusted only once the issuer's key signed them.
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) != nil {
		return identity{}, errBadIDToken
	}
	var c idClaims
	if decodeSegment(parts[1], &c) != nil || !c.valid(o.issuer, want, time.Now()) {
		return identity{}, errBadIDToken
	}
	return identity{subject: c.Subject, email: c.Email}, nil
}

// valid reports whether the claims name the issuer, are what want asks, are not
// expired, were issued and name an account.
func (c idClaims) valid(issuer string, want idWants, now time.Time) bool {
	switch {
	case c.Issuer != issuer, !slices.Contains(c.audiences(), want.client), c.Expiry == nil, c.IssuedAt == nil:
		return false
	case now.Add(-clockLeeway).After(time.Unix(int64(*c.Expiry), 0)):
		return false
	case strings.TrimSpace(c.Subject) == "", want.nonce == "":
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Nonce), []byte(want.nonce)) == 1
}

// decodeSegment reads one base64url segment of a JWT as JSON into into.
func decodeSegment(segment string, into any) error {
	raw, err := base64.RawURLEncoding.DecodeString(segment)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

// jwk is one key of a JWKS.
type jwk struct {
	Kid string `json:"kid"`
	Kty string `json:"kty"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
}

// keyOf is the RSA key of kid among keys.
//
// [SECURITY] a kid named twice, or a key that is not a strong RSA signing key, verifies nothing.
func keyOf(keys []jwk, kid string) (*rsa.PublicKey, bool) {
	named := slices.DeleteFunc(slices.Clone(keys), func(k jwk) bool { return k.Kid != kid })
	if len(named) != 1 {
		return nil, false
	}
	return named[0].rsaKey()
}

// signsRS256 reports whether the key is one for the signatures of RS256: a key
// may leave out its algorithm and its use.
func (k jwk) signsRS256() bool {
	return k.Kty == "RSA" && (k.Alg == "" || k.Alg == "RS256") && (k.Use == "" || k.Use == "sig")
}

// rsaKey is the key as an RSA signing key of RS256, and false when it is
// not one, or weaker than minRSABits.
func (k jwk) rsaKey() (*rsa.PublicKey, bool) {
	if !k.signsRS256() {
		return nil, false
	}
	n, err := base64.RawURLEncoding.DecodeString(k.N)
	if err != nil {
		return nil, false
	}
	e, err := base64.RawURLEncoding.DecodeString(k.E)
	if err != nil || len(e) == 0 || len(e) > maxExponentSize {
		return nil, false
	}
	exponent := new(big.Int).SetBytes(e).Int64()
	modulus := new(big.Int).SetBytes(n)
	if modulus.BitLen() < minRSABits || exponent < minExponent || exponent%2 == 0 {
		return nil, false
	}
	return &rsa.PublicKey{N: modulus, E: int(exponent)}, true
}
