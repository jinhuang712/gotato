package harness

import (
	"errors"
	"net/http"
	"os"
	"slices"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// errNoTask answers a request for a task that does not exist.
var errNoTask = models.ErrorOf(models.CodeNotFound, "harness: no such task")

// errNoRoute answers a path no route of the Daemon serves.
var errNoRoute = models.ErrorOf(models.CodeNotFound, "harness: no such route")

// Handler serves the Daemon's routes and the routes of the runtime's HTTP
// contract that a Client calls, listed in the contract package; every other
// path answers 404.
func (h *Harness) Handler() http.Handler {
	h.handlerOnce.Do(func() { h.handler = h.buildHandler() })
	return h.handler
}

func (h *Harness) buildHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { writeError(w, errNoRoute) })
	h.mountRuntimeRoutes(mux)
	h.mountConfigRoutes(mux)
	h.mountSessionRoutes(mux)
	h.mountMCP(mux)
	return mux
}

func (h *Harness) mountRuntimeRoutes(mux *http.ServeMux) {
	runtime := h.recovering(h.api)
	runtimeWithProfile := h.recovering(h.withSessionProfile(h.api)).ServeHTTP
	mux.Handle("GET "+contract.RuntimeRouteHealth, runtime)
	mux.Handle("GET "+contract.RuntimeRouteReady, runtime)
	mux.HandleFunc("DELETE "+contract.RuntimeRouteSession, h.whereItRuns(routeDeletes, h.deleting(h.deleteSession)))
	mux.HandleFunc("POST "+contract.RuntimeRouteAbort, h.whereItRuns(routeRuntime, h.abortSession))
	mux.HandleFunc("POST "+contract.RuntimeRouteCompact, h.whereItRuns(routeRuntime, runtimeWithProfile))
	mux.HandleFunc("GET "+contract.RuntimeRouteContext, h.whereItRuns(routeReads, runtimeWithProfile))
	mux.Handle("GET "+contract.RuntimeRouteStream, h.following(runtime))
}

func (h *Harness) mountConfigRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+contract.RouteStatus, h.status)
	mux.HandleFunc("GET "+contract.RouteEvents, h.events)
	mux.HandleFunc("GET "+contract.RouteCatalog, h.answerCatalog)
	mux.HandleFunc("POST "+contract.RouteRefreshCatalog, h.refreshCatalog)
	mux.HandleFunc("GET "+contract.RouteProvider, h.providerModels)
	mux.HandleFunc("POST "+contract.RouteProviders, h.addProvider)
	mux.HandleFunc("POST "+contract.RouteProviderKey, h.setKey)
	mux.HandleFunc("DELETE "+contract.RouteProviderKey, h.removeKey)
	mux.HandleFunc("POST "+contract.RouteProviderSignIn, h.signIn)
	mux.HandleFunc("GET "+contract.RouteProviderSignIn, h.signInState)
	mux.HandleFunc("POST "+contract.RouteShowModel, h.showModel)
	mux.HandleFunc("POST "+contract.RouteDefaultModel, h.setDefault)
	mux.HandleFunc("GET "+contract.RouteSoftCeilings, h.softCeilings)
	mux.HandleFunc("POST "+contract.RouteSoftCeilings, h.setSoftCeiling)
	mux.HandleFunc("GET "+contract.RouteScenarios, h.listScenarios)
	mux.HandleFunc("POST "+contract.RouteScenarios, h.setScenario)
	mux.HandleFunc("GET "+contract.RouteWorkspaces, h.listWorkspaces)
	mux.HandleFunc("POST "+contract.RouteWorkspaces, h.createWorkspace)
	mux.HandleFunc("POST "+contract.RouteWorkspace, h.changeWorkspace)
	mux.HandleFunc("DELETE "+contract.RouteWorkspace, h.removeWorkspace)
	mux.HandleFunc("GET "+contract.RouteRules, h.listRules)
	mux.HandleFunc("POST "+contract.RouteRules, h.saveRule)
	mux.HandleFunc("GET "+contract.RouteRule, h.getRule)
	mux.HandleFunc("POST "+contract.RouteRule, h.setRuleEnabled)
	mux.HandleFunc("DELETE "+contract.RouteRule, h.deleteRule)
	mux.HandleFunc("GET "+contract.RouteRuleProposals, h.listRuleProposals)
	mux.HandleFunc("POST "+contract.RouteRuleProposalApprove, h.approveRuleProposal)
	mux.HandleFunc("POST "+contract.RouteRuleProposalDismiss, h.dismissRuleProposal)
	mux.HandleFunc("GET "+contract.RouteExperimental, h.getExperimental)
	mux.HandleFunc("POST "+contract.RouteExperimental, h.setExperimental)
}

func (h *Harness) mountSessionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+contract.RouteSessions, h.listSessions)
	mux.HandleFunc("POST "+contract.RouteSessions, h.createSession)
	mux.HandleFunc("GET "+contract.RouteSession, h.getSession)
	mux.HandleFunc("GET "+contract.RouteSearch, h.search)
	// A fork only reads the Session it names, and makes another.
	mux.HandleFunc("POST "+contract.RouteFork, h.whereItRuns(routeReads, h.fork))
	mux.HandleFunc("POST "+contract.RoutePrompt, h.whereItRuns(routeMessage, h.prompt))
	mux.HandleFunc("POST "+contract.RouteMessages, h.whereItRuns(routeMessage, h.message))
	mux.HandleFunc("DELETE "+contract.RouteMessage, h.whereItRuns(routeChanges, h.withdraw))
	mux.HandleFunc("POST "+contract.RoutePause, h.pauseRun)
	mux.HandleFunc("POST "+contract.RouteResume, h.resumeRun)
	mux.HandleFunc("POST "+contract.RouteTitle, h.whereItRuns(routeChanges, h.rename))
	mux.HandleFunc("POST "+contract.RouteSessionWorkspace, h.whereItRuns(routeChanges, h.setSessionWorkspace))
	mux.HandleFunc("GET "+contract.RouteHelpers, h.helpers)
	mux.HandleFunc("GET "+contract.RouteSessionMCPServers, h.whereItRuns(routeReads, h.sessionMCPServers))
	mux.HandleFunc("POST "+contract.RouteSessionMCPServers, h.whereItRuns(routeChanges, h.setSessionMCPServer))
	mux.HandleFunc("GET "+contract.RouteTasks, h.tasks)
	mux.HandleFunc("POST "+contract.RouteStopTask, h.stopTask)
	mux.HandleFunc("GET "+contract.RouteTaskOutput, h.taskOutput)
	mux.HandleFunc("GET "+contract.RouteSchedules, h.orch.sched.serveList)
	mux.HandleFunc("DELETE "+contract.RouteSchedule, h.orch.sched.serveDelete)
	mux.HandleFunc("POST "+contract.RouteShutdown, h.shutdownRequested)
}

// withSessionProfile ensures the Session's stored model/effort profile is
// registered locally before serving runtime operations (/context, /compact)
// on an idle Session that another Instance created or ran.
func (h *Harness) withSessionProfile(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := r.PathValue("id"); id != "" {
			// A Session that cannot be read is the runtime's to answer for, which reads it next.
			if f, err := h.factsNow(r.Context(), id); err == nil && (f.model != "" || f.effort != "") {
				_, _ = h.ensureProfile(f.model, f.effort)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// status answers GET RouteStatus.
func (h *Harness) status(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, contract.Status{
		PID:        os.Getpid(),
		Version:    h.cfg.Version,
		StartedAt:  h.started,
		Socket:     h.cfg.Socket,
		DataDir:    h.cfg.DataDir,
		GlobalDir:  h.cfg.GlobalDir,
		Draining:   h.isDraining(),
		Leases:     h.Leases(),
		Running:    h.runningHere(),
		Paused:     h.pauses.personPaused(),
		Extensions: h.extensions(),
	})
}

// tasks answers GET RouteTasks, with the tasks of the other Daemons of the
// desk too.
func (h *Harness) tasks(w http.ResponseWriter, r *http.Request) {
	list := contract.TaskList{Tasks: []contract.TaskInfo{}}
	if h.cfg.Tasks != nil {
		list.Tasks = append(list.Tasks, h.cfg.Tasks.Tasks()...)
	}
	if !isForwarded(r) {
		list.Tasks = append(list.Tasks, h.tasksElsewhere(r.Context())...)
		slices.SortStableFunc(list.Tasks, func(a, b contract.TaskInfo) int { return b.StartedAt.Compare(a.StartedAt) })
	}
	writeJSON(w, http.StatusOK, list)
}

// stopTask answers POST RouteStopTask, for a task of this Daemon or of
// another one of the desk.
func (h *Harness) stopTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var err error = errNoTask
	if h.cfg.Tasks != nil {
		err = h.cfg.Tasks.StopTask(id)
	}
	if err != nil && (isForwarded(r) || !h.stopTaskElsewhere(r.Context(), id)) {
		writeError(w, errors.Join(errNoTask, err))
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}

// shutdownRequested answers POST RouteShutdown and closes Shutdown.
func (h *Harness) shutdownRequested(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusAccepted, struct{}{})
	h.shutdownOnce.Do(func() { close(h.shutdown) })
}
