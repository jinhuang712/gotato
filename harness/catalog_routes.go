package harness

import (
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// answerCatalog answers GET RouteCatalog.
func (h *Harness) answerCatalog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.describe(r.URL.Query().Get("workspace")))
}

// refreshCatalog answers POST RouteRefreshCatalog: it fetches the catalog
// again, tells the Clients, and answers with the Catalog.
func (h *Harness) refreshCatalog(w http.ResponseWriter, r *http.Request) {
	if err := h.models.Refresh(r.Context()); err != nil {
		// [FAILURE-CLASS] a failed fetch changed nothing, and its words name only the public source.
		writeError(w, &models.RuntimeError{Code: models.CodeModelFailure, Message: err.Error(), NotRun: true, Retryable: true})
		return
	}
	h.hub.send(contract.NoticeCatalog)
	writeJSON(w, http.StatusOK, h.describe(r.URL.Query().Get("workspace")))
}

// describe is the Catalog of a workspace.
func (h *Harness) describe(workspace string) contract.Catalog {
	setup := h.setup()
	catalog := contract.Catalog{
		KeySet:        h.keySet(setup),
		Providers:     setup.Providers,
		Models:        setup.Models,
		DefaultModel:  setup.Default.Model,
		DefaultEffort: setup.Default.Effort,
		Workspace:     workspace,
	}
	if h.cfg.Describe != nil {
		catalog.Rules, catalog.Skills, catalog.Problems = h.cfg.Describe(workspace)
	}
	catalog.Problems = append(catalog.Problems, setup.Problems...)
	return catalog
}
