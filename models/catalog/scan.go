package catalog

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
)

// skipModels unmarshals the models of a provider as nothing, without
// holding them.
var skipModels = json.WithUnmarshalers(json.UnmarshalFromFunc(func(d *jsontext.Decoder, _ *map[string]Model) error {
	return d.SkipValue()
}))

// Parse reads a Catalog in its own form, as Store keeps it.
func Parse(raw []byte) (Catalog, error) { return scan(bytes.NewReader(raw), every) }

// every accepts every provider.
func every(string) bool { return true }

// scan reads a Catalog in its own form from r as it streams by: every
// provider, with the models of only the providers want accepts.
func scan(r io.Reader, want func(id string) bool) (Catalog, error) {
	// The check for a name twice in an object would hold every name of the
	// catalog; the catalog is written by json.Marshal, which names each once.
	d := jsontext.NewDecoder(r, jsontext.AllowDuplicateNames(true))
	c := Catalog{Providers: map[string]Provider{}}
	if _, err := d.ReadToken(); err != nil {
		return Catalog{}, fmt.Errorf("catalog: scan: %w", err)
	}
	for d.PeekKind() == '"' {
		name, err := d.ReadToken()
		if err == nil && name.String() == "providers" && d.PeekKind() == '{' {
			err = scanProviders(d, c.Providers, want)
		} else if err == nil {
			err = d.SkipValue()
		}
		if err != nil {
			return Catalog{}, fmt.Errorf("catalog: scan: %w", err)
		}
	}
	if _, err := d.ReadToken(); err != nil {
		return Catalog{}, fmt.Errorf("catalog: scan: %w", err)
	}
	return c, nil
}

// scanProviders reads the object of the providers into providers.
func scanProviders(d *jsontext.Decoder, providers map[string]Provider, want func(id string) bool) error {
	if _, err := d.ReadToken(); err != nil {
		return err
	}
	for d.PeekKind() == '"' {
		token, err := d.ReadToken()
		if err != nil {
			return err
		}
		id := token.String()
		var p Provider
		opts := skipModels
		if want(id) {
			opts = nil
		}
		if err := json.UnmarshalDecode(d, &p, opts); err != nil {
			return err
		}
		providers[id] = p
	}
	_, err := d.ReadToken()
	return err
}
