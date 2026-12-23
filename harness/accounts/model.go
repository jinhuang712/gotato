package accounts

import (
	"context"
	"errors"
	"sync"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/provider"
)

// providerModel is a model of a profile, which outlives changes of the
// person's files. It builds the Model of the files as they stand when a
// request needs another one than the last, and so keeps its connections.
type providerModel struct {
	read func() *setup
	// renew renews the sign-in with ChatGPT when its token is near its
	// expiry.
	renew      func(ctx context.Context) error
	id, effort string

	mu    sync.Mutex
	built models.Model
	from  reached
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
	return current.Stream(ctx, request)
}

// Config implements models.Model.
func (m *providerModel) Config() models.ModelConfig {
	return provider.Describe(m.read().providers, m.id, m.effort)
}

// current is the Model as the files stand. It is built again only when
// they changed it, so its connections are kept. A model of the ChatGPT
// provider has its sign-in renewed first when its token is near its expiry.
func (m *providerModel) current(ctx context.Context) (models.Model, error) {
	s, err := m.renewed(ctx)
	if err != nil {
		return nil, err
	}
	found, ok := s.connectedModel(m.id)
	if !ok {
		// [CONTRACT] with no key a Session can still be created and listed; its
		// profile needs a model, and a Prompt is refused before it reaches it.
		return nil, errNoKey
	}
	now := reached{conn: found.Conn(), config: found.Describe(m.effort)}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.built != nil && now == m.from {
		return m.built, nil
	}
	built, err := provider.New(s.providers, found.ID, m.effort)
	if err != nil {
		return nil, err
	}
	m.built, m.from = built, now
	return built, nil
}

// renewed is the setup as the files stand, read again after the sign-in
// with ChatGPT is renewed when the model is the ChatGPT provider's.
func (m *providerModel) renewed(ctx context.Context) (*setup, error) {
	s := m.read()
	if found, ok := s.find(m.id); !ok || found.Account.ID != provider.ChatGPT {
		return s, nil
	}
	err := m.renew(ctx)
	switch {
	case err == nil:
		return m.read(), nil
	case errors.Is(err, errSignInAgain):
		return nil, err
	}
	// [FAILURE-CLASS] a sign-in that cannot be renewed refuses the Run as one with no key, which says to sign in again.
	return nil, errors.Join(errSignInAgain, err)
}
