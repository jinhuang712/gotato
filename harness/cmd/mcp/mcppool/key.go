package mcppool

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The header that a server of a URL is sent its key in when its definition names
// none, and the scheme before the key there.
const (
	keyHeader = "Authorization"
	keyScheme = "Bearer"
)

// errKeyForm refuses a key that is not one line.
var errKeyForm = errors.New("a key is one line of text")

// keyPlace is where a definition keeps the key of its server.
type keyPlace struct {
	// name is the variable, or the header for a server of a URL, and scheme the
	// word before the key in it, if any.
	name, scheme string
	// named says that the definition has the name, and filled that it has a key
	// there.
	named, filled bool
}

// keyPlaceOf finds where a definition keeps its key: the first name of one that
// is blank, else the only one. ok is false for a definition of several keys, of
// one in its URL, or of a command that names none.
func keyPlaceOf(def contract.MCPServer) (place keyPlace, ok bool) {
	values, http := def.Env, kindOf(def) == contract.MCPKindHTTP
	if http {
		values = def.Headers
	}
	var filled []keyPlace
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if !namesKey(name) {
			continue
		}
		place := placeAt(name, values[name])
		if !place.filled {
			return place, true
		}
		filled = append(filled, place)
	}
	switch {
	case len(filled) == 1:
		return filled[0], true
	case len(filled) == 0 && http && len(urlCredentialLocations(def.URL)) == 0:
		return keyPlace{name: keyHeader, scheme: keyScheme}, true
	}
	return keyPlace{}, false
}

// placeAt reads what a definition has under a name of a key. A placeholder such
// as ${TOKEN} is no key: nothing fills it in.
func placeAt(name, value string) keyPlace {
	value = strings.TrimSpace(value)
	place := keyPlace{name: name, named: true}
	scheme, key, _ := strings.Cut(value, " ")
	if strings.EqualFold(scheme, keyScheme) || key != "" && strings.EqualFold(name, keyHeader) {
		place.scheme, value = scheme, strings.TrimSpace(key)
	}
	place.filled = literalValue(value)
	if !place.filled && strings.EqualFold(name, keyHeader) {
		place.scheme = cmp.Or(place.scheme, keyScheme)
	}
	return place
}

// namesKey reports whether a variable or a header is named like a key.
func namesKey(name string) bool {
	return credentialName(name) || strings.EqualFold(name, keyHeader) || strings.HasSuffix(strings.ToLower(name), "_key")
}

// value is what the place holds for a key: the key after the scheme, unless the
// person gave the scheme with it.
func (p keyPlace) value(key string) string {
	if scheme, _, found := strings.Cut(key, " "); key == "" || p.scheme == "" || found && strings.EqualFold(scheme, p.scheme) {
		return key
	}
	return p.scheme + " " + key
}

// keyOf is what a server that is on waits for. refused says that its endpoint
// refused the last connect.
func keyOf(def contract.MCPServer, refused bool) contract.MCPKey {
	place, ok := keyPlaceOf(def)
	switch {
	case !ok:
		return ""
	case !place.filled && (place.named || refused):
		return contract.MCPKeyMissing
	case refused:
		return contract.MCPKeyRefused
	}
	return ""
}

// secretsOf is the change of a definition that puts key in its place.
func secretsOf(def contract.MCPServer, key string) (map[string]string, error) {
	key = strings.TrimSpace(key)
	// [SECURITY] a key with a line break would write a header of its own into every request.
	if strings.ContainsFunc(key, unicode.IsControl) {
		return nil, errKeyForm
	}
	place, ok := keyPlaceOf(def)
	switch {
	case !ok:
		return nil, errors.New("its definition does not say which of its values is the key")
	case key == "" && !place.named:
		return nil, errors.New("it has no key")
	}
	return map[string]string{place.name: place.value(key)}, nil
}
