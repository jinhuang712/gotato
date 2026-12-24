package window

import (
	"context"
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// keyFile is the file the providers' keys are set in. A binding that calls
// it follows the Daemon's status.
func (m *modelsView) keyFile() string { return filepath.Join(m.a.globalDir(), contract.KeyFile) }

// modelsFile is the file the default and the models offered are set in. A
// binding that calls it follows the Daemon's status.
func (m *modelsView) modelsFile() string { return filepath.Join(m.a.globalDir(), contract.ModelsFile) }

// listedProviders are the providers the person connected or named in the
// models file, connected first. A binding that calls it follows the catalog.
func (m *modelsView) listedProviders() []contract.ProviderInfo {
	var connected, added []contract.ProviderInfo
	for _, p := range m.a.catalog.Get().Providers {
		switch {
		case p.Connected:
			connected = append(connected, p)
		case p.Added:
			added = append(added, p)
		}
	}
	return append(connected, added...)
}

// followModels reads the models of each connected provider as the page opens, and
// again at each word of the catalog: one connects, a refresh brings models, or a
// switch was turned elsewhere.
func (m *modelsView) followModels() {
	ui.Watch(m.a.catalog.words.Get, func(int, int) { m.readModels() })
}

func (m *modelsView) readModels() {
	m.unread.Set("")
	before, held := m.held.Peek(), map[string]*mirror[contract.ProviderModels]{}
	for _, p := range ui.Untrack(m.listedProviders) {
		if !p.Connected {
			continue
		}
		models, ok := before[p.ID]
		if !ok {
			models = m.modelsOf(p.ID)
		}
		held[p.ID] = models
		models.reload()
	}
	m.held.Set(held)
}

// modelsOf returns the models of a provider, which the Daemon has not given yet.
func (m *modelsView) modelsOf(provider string) *mirror[contract.ProviderModels] {
	return newMirror(m.a.daemon, always(func(daemon Backend, ctx context.Context) (contract.ProviderModels, error) {
		return daemon.Provider(ctx, provider)
	}), func(err error) {
		if err != nil {
			m.unread.Set(problemOf("The models could not be read", err))
		}
	})
}

// told is what follows a change of the person's files: the page says beside
// about what could not be done, or then runs. What it said of the change before
// goes at once.
func (m *modelsView) told(failed, about string, then func()) func(err error) {
	f := m.form
	f.asks()
	return func(err error) {
		if err != nil {
			if f.shows() {
				m.problemAt.Set(about)
			}
			f.refused(failed, err)
			return
		}
		then()
	}
}

// mistyped says at the top of the page what is wrong with what the person typed.
func (m *modelsView) mistyped(words string) {
	m.problemAt.Set("")
	m.form.problem.Set(words)
}

// changeFiles changes the person's files on the Daemon in a way that the catalog
// shows once it is read again.
func (m *modelsView) changeFiles(failed, about string, send func(daemon Backend, ctx context.Context) error) {
	m.a.catalog.change(change[contract.Catalog]{send: send}, m.told(failed, about, func() {}))
}

// refreshCatalog fetches the catalog again on the Daemon.
func (m *modelsView) refreshCatalog() {
	workspace := m.a.workspace.Peek()
	m.changeFiles("The catalog could not be refreshed", "", func(daemon Backend, ctx context.Context) error {
		_, err := daemon.RefreshCatalog(ctx, workspace)
		return err
	})
}
