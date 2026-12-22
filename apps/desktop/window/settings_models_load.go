package window

import (
	"context"
	"maps"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// hold keeps a provider's models, or lets them go with an empty provider.
func (m *modelsView) hold(id string, models contract.ProviderModels) {
	held := maps.Clone(m.held.Peek())
	if models.Provider.ID == "" {
		delete(held, id)
	} else {
		held[id] = models
	}
	m.held.Set(held)
}

// keyFile is the file the providers' keys are set in. A binding that calls
// it follows the Daemon's status.
func (a *App) keyFile() string { return filepath.Join(a.globalDir(), contract.KeyFile) }

// modelsFile is the file the default and the models offered are set in. A
// binding that calls it follows the Daemon's status.
func (a *App) modelsFile() string { return filepath.Join(a.globalDir(), contract.ModelsFile) }

// listedProviders are the providers the person connected or named in the
// models file, connected first. A binding that calls it follows the catalog.
func (a *App) listedProviders() []contract.ProviderInfo {
	var connected, added []contract.ProviderInfo
	for _, p := range a.catalog.Get().Providers {
		switch {
		case p.Connected:
			connected = append(connected, p)
		case p.Added:
			added = append(added, p)
		}
	}
	return append(connected, added...)
}

// missing is what followModels follows: whether the Daemon answers, and the
// connected providers whose models the page does not hold, one ID a line.
type missing struct {
	up  bool
	ids string
}

// followModels asks for the models of each connected provider the page does
// not hold, as the page opens, as one connects, and once the Daemon answers
// again after models could not be read.
func (a *App) followModels() {
	m := &a.models
	ui.Watch(a.missingModels, func(v, before missing) {
		for id := range strings.SplitSeq(v.ids, "\n") {
			switch {
			case id == "":
			case !m.loading[id]:
				a.loadProvider(id)
			case v.up && !before.up:
				// [LIVENESS] a request sent while the Daemon was away may still fail, and nothing else asks again.
				m.again[id] = true
			}
		}
	})
}

// missingModels reads what followModels follows. A binding that calls it
// follows the catalog, the models held and the link to the Daemon.
func (a *App) missingModels() missing {
	held := a.models.held.Get()
	var ids []string
	for _, p := range a.listedProviders() {
		if _, ok := held[p.ID]; p.Connected && !ok {
			ids = append(ids, p.ID)
		}
	}
	return missing{up: a.link.Get() == linkUp, ids: strings.Join(ids, "\n")}
}

// loadProvider asks the Daemon for a provider's models.
func (a *App) loadProvider(id string) {
	if a.cfg.Backend == nil {
		return
	}
	m := &a.models
	m.loading[id] = true
	go func() {
		models, err := a.cfg.Backend.Provider(a.ctx, id)
		a.cfg.Post(func() {
			again := m.again[id]
			delete(m.loading, id)
			delete(m.again, id)
			switch {
			case !m.open:
			case err != nil && again:
				a.loadProvider(id)
			case err != nil:
				m.fail("", problemOf("The models could not be read", err))
			default:
				m.hold(id, models)
				if m.problem.Peek() != "" && m.problemAt.Peek() == "" {
					m.fail("", "")
				}
			}
		})
	}()
}

// change runs a change of the person's files on the Daemon, off the UI
// thread. When it is done the catalog is read again, the models of the
// provider about, when it is not "", let go so that they are read again,
// and each of after runs; when it failed, the page says what could not be
// done, beside about.
func (a *App) change(failed, about string, do func(ctx context.Context) error, after ...func()) {
	if a.cfg.Backend == nil {
		return
	}
	m := &a.models
	m.fail("", "")
	go func() {
		err := do(a.ctx)
		a.cfg.Post(func() {
			if err != nil {
				m.fail(about, problemOf(failed, err))
				return
			}
			if about != "" && m.open {
				m.hold(about, contract.ProviderModels{})
			}
			a.reload()
			for _, fn := range after {
				fn()
			}
		})
	}()
}

// refreshCatalog fetches the catalog again on the Daemon.
func (a *App) refreshCatalog() {
	workspace := a.workspace.Peek()
	a.change("The catalog could not be refreshed", "", func(ctx context.Context) error {
		_, err := a.cfg.Backend.RefreshCatalog(ctx, workspace)
		return err
	})
}
