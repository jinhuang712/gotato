package accounts

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/provider"
	"github.com/jinhuang712/gotato/models/wire"
)

// resends is how often the harness sends a request again: some fifteen seconds
// of trying for a provider that is down, and as many waits as one that is busy
// names.
const resends = 5

// patience is how the harness sends a request again that a provider refused or
// did not answer. A Run that ends there waits for a person to go on, who may be
// away, so it is more patient than a program that calls a model once
// (wire.DefaultRetry). A person who does not want to wait stops the Run.
var patience = wire.Retry{Max: resends, Backoff: time.Second, MaxWait: 2 * time.Minute}

// providerModel is a model of a profile, which outlives changes of the
// person's files. It builds the Model of the files as they stand when a
// request needs another one than the last, and so keeps its connections.
type providerModel struct {
	read func() *setup
	// signIn is the sign-in with ChatGPT, which a model of that provider needs.
	signIn     *signIn
	id, effort string

	mu    sync.Mutex
	built *builtModel
}

// builtModel is a Model with what it was built from.
type builtModel struct {
	models.Model

	from reached
	// token is the access token of the sign-in it sends, "" for a provider with
	// a key.
	token string
}

// reached is what a built model depends on: how it is reached and what it
// says of itself. A change of either builds it again.
type reached struct {
	conn   provider.Conn
	config models.ModelConfig
}

// Stream implements models.Model.
func (m *providerModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	current, err := m.current(ctx)
	if err != nil {
		return nil, err
	}
	stream, err := current.Stream(ctx, request)
	if current.token == "" || !unauthorized(err) || m.signIn.spend(current.token) != nil {
		return stream, err
	}
	// The API can end a token before its time, so the request goes once more
	// with a renewed one. Nothing of a reply was read yet.
	if current, err = m.current(ctx); err != nil {
		return nil, err
	}
	return current.Stream(ctx, request)
}

// unauthorized reports whether err is a provider's refusal of the key.
func unauthorized(err error) bool {
	refused, ok := errors.AsType[*wire.Error](err)
	return ok && refused.StatusCode == http.StatusUnauthorized
}

// Config implements models.Model.
func (m *providerModel) Config() models.ModelConfig {
	return provider.Describe(m.read().providers, m.id, m.effort)
}

// current is the Model as the files stand. It is built again only when
// they changed it, so its connections are kept. A model of the ChatGPT
// provider has its sign-in renewed first when its token is near its expiry.
func (m *providerModel) current(ctx context.Context) (*builtModel, error) {
	s, err := m.renewed(ctx)
	if err != nil {
		return nil, err
	}
	found, err := s.chosenModel(m.id)
	if err != nil {
		return nil, err
	}
	if found.ID == "" {
		// [CONTRACT] with no key a Session can still be created and listed; its profile needs a model, and a Prompt is refused before it reaches it.
		return nil, errNoKey
	}
	now := reached{conn: found.Conn(), config: found.Describe(m.effort)}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.built != nil && now == m.built.from {
		return m.built, nil
	}
	built, err := provider.New(s.providers, found.ID, m.effort, wire.WithRetry(patience))
	if err != nil {
		return nil, err
	}
	m.built = &builtModel{Model: built, from: now}
	if found.Account.ID == provider.ChatGPT {
		m.built.token = s.token
	}
	return m.built, nil
}

// renewed is the setup as the files stand, read again after the sign-in
// with ChatGPT is renewed when the model is the ChatGPT provider's.
func (m *providerModel) renewed(ctx context.Context) (*setup, error) {
	s := m.read()
	if found, ok := s.find(m.id); !ok || found.Account.ID != provider.ChatGPT {
		return s, nil
	}
	if err := m.signIn.renew(ctx); err != nil {
		return nil, err
	}
	return m.read(), nil
}
