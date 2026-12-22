package harness

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// maxBody is the largest request body the Daemon's routes read.
const maxBody = 1 << 20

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
	runtimeWithProfile := h.recovering(h.withSessionProfile(h.api))
	mux.Handle("GET "+contract.RuntimeRouteHealth, runtime)
	mux.Handle("GET "+contract.RuntimeRouteReady, runtime)
	mux.Handle("DELETE "+contract.RuntimeRouteSession, h.whereItRuns(h.deleting(http.HandlerFunc(h.deleteSession))))
	mux.Handle("POST "+contract.RuntimeRouteAbort, h.whereItRuns(http.HandlerFunc(h.abortSession)))
	mux.Handle("POST "+contract.RuntimeRouteCompact, h.whereItRuns(runtimeWithProfile))
	mux.Handle("GET "+contract.RuntimeRouteContext, h.whereItRuns(runtimeWithProfile))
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
	mux.Handle("POST "+contract.RoutePrompt, h.whereItRuns(http.HandlerFunc(h.prompt)))
	mux.Handle("POST "+contract.RouteMessages, h.whereItRuns(http.HandlerFunc(h.message)))
	mux.Handle("DELETE "+contract.RouteMessage, h.whereItRuns(http.HandlerFunc(h.withdraw)))
	mux.HandleFunc("POST "+contract.RoutePause, h.pauseRun)
	mux.HandleFunc("POST "+contract.RouteResume, h.resumeRun)
	mux.Handle("POST "+contract.RouteTitle, h.whereItRuns(http.HandlerFunc(h.rename)))
	mux.Handle("POST "+contract.RouteSessionWorkspace, h.whereItRuns(http.HandlerFunc(h.setSessionWorkspace)))
	mux.Handle("POST "+contract.RouteFork, h.whereItRuns(http.HandlerFunc(h.fork)))
	mux.HandleFunc("GET "+contract.RouteHelpers, h.helpers)
	mux.Handle("GET "+contract.RouteSessionMCPServers, h.whereItRuns(http.HandlerFunc(h.sessionMCPServers)))
	mux.Handle("POST "+contract.RouteSessionMCPServers, h.whereItRuns(http.HandlerFunc(h.setSessionMCPServer)))
	mux.HandleFunc("GET "+contract.RouteTasks, h.tasks)
	mux.HandleFunc("POST "+contract.RouteStopTask, h.stopTask)
	mux.HandleFunc("GET "+contract.RouteTaskOutput, h.taskOutput)
	mux.HandleFunc("GET "+contract.RouteSchedules, h.listSchedulesRoute)
	mux.HandleFunc("DELETE "+contract.RouteSchedule, h.deleteScheduleRoute)
	mux.HandleFunc("POST "+contract.RouteShutdown, h.shutdownRequested)
}

// withSessionProfile ensures the Session's stored model/effort profile is
// registered locally before serving runtime operations (/context, /compact)
// on an idle Session that another Instance created or ran.
func (h *Harness) withSessionProfile(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := r.PathValue("id"); id != "" {
			if f, err := h.factsForMutation(r.Context(), id); err == nil && (f.model != "" || f.effort != "") {
				_, _ = h.ensureProfile(f.model, f.effort)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// deleting serializes local HTTP session deletion cleanup with explicit ID
// recreation so delayed watcher events never destroy a replacement Session.
func (h *Harness) deleting(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if id == "" {
			next.ServeHTTP(w, r)
			return
		}
		// [CONCURRENCY] a Client sees run_ended before the Run's admission is released, so a delete sent then waits and is not refused.
		if err := h.waitForEnding(r.Context(), id); err != nil {
			writeError(w, err)
			return
		}
		if h.serveLocalDelete(w, r, id, next) {
			h.scheduleSweeps()
			h.hub.send(contract.NoticeSessions)
		}
	})
}

func (h *Harness) serveLocalDelete(w http.ResponseWriter, r *http.Request, id string, next http.Handler) bool {
	defer h.sessionLife.lock(id)()
	// [CONCURRENCY] a request canceled while it waited for the last Run or for this lock changes no schedule and deletes nothing.
	if err := r.Context().Err(); err != nil {
		writeError(w, err)
		return false
	}
	if h.isAdmitted(id) || h.isRunning(id) {
		writeError(w, host.ErrBusy)
		return false
	}
	h.beginLocalDelete(id)
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	next.ServeHTTP(rec, r)
	if rec.status >= http.StatusOK && rec.status < http.StatusMultipleChoices {
		h.cleanupDeletedLocal(id)
		h.finishLocalDelete(id)
		return true
	}
	h.cancelLocalDelete(id)
	return false
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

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

// errorBody is the body of an error answer, as the runtime's contract
// writes it.
type errorBody struct {
	Code      string `json:"code,omitempty"`
	Message   string `json:"message"`
	NotRun    bool   `json:"not_run,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
	Writer    string `json:"writer,omitempty"`
}

// daemonStatus is the status of an error whose code the runtime does not have.
var daemonStatus = map[string]int{
	contract.CodeNoKey:             http.StatusBadRequest,
	contract.CodeOutputGone:        http.StatusGone,
	contract.CodeOutputUnavailable: http.StatusNotImplemented,
}

// writeError answers with err, with the status the runtime gives its code.
func writeError(w http.ResponseWriter, err error) {
	body := errorBody{Message: err.Error(), NotRun: models.NotRun(err), Retryable: models.Retryable(err)}
	status := httpapi.StatusFor(err)
	if runtimeErr, ok := errors.AsType[*models.RuntimeError](err); ok {
		body.Code = string(runtimeErr.Code)
		if own, ok := daemonStatus[body.Code]; ok {
			status = own
		}
		writeRetryAfter(w, runtimeErr)
	}
	if isNotFound(err) {
		status, body.Code = http.StatusNotFound, string(models.CodeNotFound)
	}
	writeErrorHeaders(w, err, &body)
	// [SECURITY] a 5xx keeps store and file details in the log, out of the answer.
	if status >= http.StatusInternalServerError && !body.NotRun {
		log.Printf("harness: %d: %v", status, err)
		body.Message = http.StatusText(status)
	}
	writeJSON(w, status, body)
}

func writeRetryAfter(w http.ResponseWriter, runtimeErr *models.RuntimeError) {
	if ms, err := strconv.ParseInt(runtimeErr.Details["retry_after_ms"], 10, 64); err == nil && ms > 0 {
		w.Header().Set("Retry-After", strconv.FormatInt(wholeSeconds(time.Duration(ms)*time.Millisecond), 10))
	}
}

func writeErrorHeaders(w http.ResponseWriter, err error, body *errorBody) {
	if writer, ok := host.WriterOf(err); ok && writer != "" {
		body.Writer = writer
		w.Header().Set(httpapi.WriterHeader, writer)
	}
	if body.NotRun {
		w.Header().Set(httpapi.NotRunHeader, "true")
	}
	if body.Retryable {
		w.Header().Set(httpapi.RetryableHeader, "true")
	}
}

// writeJSON answers with value as JSON.
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// decode reads a request body into into; an empty body leaves it zero. It
// answers the request itself and reports false when the body is wrong.
func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	return decodeUpTo(w, r, maxBody, into)
}

// decodeMessage decodes a body that holds a message and its files.
func decodeMessage(w http.ResponseWriter, r *http.Request, into any) bool {
	return decodeUpTo(w, r, maxMessageBody, into)
}

// decodeUpTo decodes a body of at most limit bytes into into, and answers the
// request when it cannot.
func decodeUpTo(w http.ResponseWriter, r *http.Request, limit int64, into any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(into)
	if errors.Is(err, io.EOF) {
		return true
	}
	if err != nil {
		writeDecodeError(w, err)
		return false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			writeBodyTooLarge(w)
			return false
		}
		writeError(w, models.ErrorOf(models.CodeInvalidArgument, "harness: the request body has trailing data"))
		return false
	}
	return true
}

func writeDecodeError(w http.ResponseWriter, err error) {
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		writeBodyTooLarge(w)
		return
	}
	writeError(w, models.ErrorOf(models.CodeInvalidArgument, "harness: the request body is wrong: "+err.Error()))
}

func writeBodyTooLarge(w http.ResponseWriter) {
	writeJSON(w, http.StatusRequestEntityTooLarge, errorBody{
		Code:    codeBodyTooLarge,
		Message: "harness: request body too large",
	})
}

func wholeSeconds(d time.Duration) int64 {
	seconds := int64(d / time.Second)
	if d%time.Second > 0 {
		seconds++
	}
	return seconds
}
