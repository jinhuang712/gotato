package harness

import (
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// answerCatalog answers GET RouteCatalog.
func (h *Harness) answerCatalog(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, http.StatusOK, h.describe(r.URL.Query().Get("workspace")))
}

// refreshCatalog answers POST RouteRefreshCatalog: it fetches the catalog
// again, tells the Clients, and answers with the Catalog.
func (h *Harness) refreshCatalog(w http.ResponseWriter, r *http.Request) {
	if err := h.models.Refresh(r.Context()); err != nil {
		// [FAILURE-CLASS] a failed fetch changed nothing, and its words name only the public source.
		WriteError(w, &models.RuntimeError{Code: models.CodeModelFailure, Message: err.Error(), NotRun: true, Retryable: true})
		return
	}
	h.tellCatalog()
	WriteJSON(w, http.StatusOK, h.describe(r.URL.Query().Get("workspace")))
}

// describe is the Catalog of a workspace.
func (h *Harness) describe(workspace string) contract.Catalog {
	setup := h.setup()
	h.seeCatalog(setup)
	catalog := setup.Catalog
	catalog.KeySet, catalog.Workspace = h.hasKey(setup), workspace
	catalog.Problems = nil
	h.listConfig(&catalog)
	if h.cfg.Problems != nil {
		catalog.Problems = append(catalog.Problems, h.cfg.Problems()...)
	}
	catalog.Problems = append(catalog.Problems, setup.Problems...)
	return catalog
}
