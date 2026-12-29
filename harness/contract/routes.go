package contract

// MaxBodyBytes is the most that a request to the Daemon's routes may hold. One
// that carries a message may hold more, since its files come with it.
const MaxBodyBytes = 1 << 20

// The routes the Daemon serves beside the runtime's HTTP contract. A Run
// started through the runtime's own routes lives as long as its request, so
// these routes start a Run on the Daemon's side and answer at once.
const (
	// RouteStatus answers GET with a Status.
	RouteStatus = "/daemon/v1/status"
	// RouteEvents answers GET with a server-sent-event stream of Notices. The
	// open connection is the Client's lease on the Daemon.
	RouteEvents = "/daemon/v1/events"
	// RouteCatalog answers GET with a Catalog; the query "workspace" names the
	// directory whose rules and skills it lists.
	RouteCatalog = "/daemon/v1/catalog"
	// RouteRefreshCatalog answers POST by fetching the catalog of providers
	// and models again, and then answers as RouteCatalog does.
	RouteRefreshCatalog = "/daemon/v1/catalog/refresh"
	// RouteSessions answers GET with a SessionList and POST (NewSession) with
	// the SessionInfo of the Session it created.
	RouteSessions = "/daemon/v1/sessions"
	// RouteSession answers GET with the SessionInfo of one Session, or 404.
	RouteSession = "/daemon/v1/sessions/{id}"
	// RouteSearch answers GET with a SearchResult of the text the query "q"
	// gives.
	RouteSearch = "/daemon/v1/search"
	// RoutePrompt answers POST (Prompt) with 202 once the Run is admitted. The
	// pattern's {id} is the Session.
	RoutePrompt = "/daemon/v1/sessions/{id}/prompt"
	// RouteMessages answers POST (Message) with a Sent.
	RouteMessages = "/daemon/v1/sessions/{id}/messages"
	// RouteMessage answers DELETE with a Withdrawn once the Steer or FollowUp
	// {message} that waits for the Run of the Session {id} is taken back, and
	// 409 invalid_state when it does not wait any more. An Interrupt cannot be
	// taken back.
	RouteMessage = "/daemon/v1/sessions/{id}/messages/{message}"
	// RoutePause answers POST, which has no body, with 204 once the pause of the
	// Run of the Session {id} is accepted: a person's pause, which holds the
	// helpers the Run depends on too. Work in flight can finish first, and
	// SessionInfo.Pause says how far the pause is.
	RoutePause = "/daemon/v1/sessions/{id}/pause"
	// RouteResume answers POST, which has no body, with 204 once the pause
	// RoutePause made is lifted, and no other. The same Run goes on: there is no
	// new prompt or Run, and nothing is rewound.
	RouteResume = "/daemon/v1/sessions/{id}/resume"
	// RouteAbortRun answers POST with 202 by stopping Run {run} of Session {id}
	// only when {run} is still the active Run on that Session, failing with
	// no_run otherwise. Using a distinct route ensures older Daemons reject it
	// with no_route rather than unconditionally stopping a different Run.
	RouteAbortRun = "/daemon/v1/sessions/{id}/runs/{run}/abort"
	// RouteTitle answers POST (Rename) with 204 once the title the person
	// gave is kept. The Agent's later reports do not replace it.
	RouteTitle = "/daemon/v1/sessions/{id}/title"
	// RouteFork answers POST (Fork) with the SessionInfo of a new Session that
	// holds a copy of this one's history. Either can then be deleted.
	RouteFork = "/daemon/v1/sessions/{id}/fork"
	// RouteHelpers answers GET with a HelperList: the helpers the Session {id}
	// spawned, with what each used.
	RouteHelpers = "/daemon/v1/sessions/{id}/helpers"
	// RouteTasks answers GET with a TaskList.
	RouteTasks = "/daemon/v1/tasks"
	// RouteStopTask answers POST by stopping the background task {id}.
	RouteStopTask = "/daemon/v1/tasks/{id}/stop"
	// RouteTaskOutput answers GET with a TaskOutput: what the background task
	// {id} wrote. The query "from" is a byte offset, which counts back from
	// the end when it is negative, and "max" the most bytes to answer, at
	// least 4. With neither, the answer starts at the start and holds
	// MaxTaskOutputBytes bytes, which a larger max does not raise. It answers 404
	// not_found for a task that does not exist, 410 CodeOutputGone and 501
	// CodeOutputUnavailable.
	RouteTaskOutput = "/daemon/v1/tasks/{id}/output"
	// RouteShutdown answers POST by draining the Daemon and ending it.
	RouteShutdown = "/daemon/v1/shutdown"
	// RouteProviders answers POST (NewProvider) with the ProviderInfo of the
	// provider it named in ModelsFile.
	RouteProviders = "/daemon/v1/providers"
	// RouteProvider answers GET with the ProviderModels of the provider {id}.
	RouteProvider = "/daemon/v1/providers/{id}"
	// RouteProviderKey answers POST (SetKey) with 204 once the key of the
	// provider {id} is written to KeyFile, and DELETE with 204 once it is
	// removed from it. Both are refused with invalid_argument while the
	// Daemon's environment sets a key that counts before the file. No route
	// ever answers with a key.
	RouteProviderKey = "/daemon/v1/providers/{id}/key"
	// RouteProviderSignIn answers POST with the SignIn of a new sign-in to
	// the provider {id}, which only ProviderChatGPT has: its URL, which the
	// person opens, and SignInPending. The Daemon finishes the sign-in in
	// the background, bounded by a timeout, and sends NoticeCatalog once the
	// provider is connected. GET answers the SignIn of the last sign-in, and
	// 404 when there was none.
	RouteProviderSignIn = "/daemon/v1/providers/{id}/sign-in"
	// RouteShowModel answers POST (ShowModel) with 204 once the model is
	// shown in the composer, or no longer is.
	RouteShowModel = "/daemon/v1/models/shown"
	// RouteDefaultModel answers POST (SetDefault) with 204 once the model is
	// the default of a new conversation.
	RouteDefaultModel = "/daemon/v1/models/default"
	// RouteSoftCeilings answers GET with the SoftCeilings of the models
	// offered; with the query "suggest=true" it also works out which would
	// have served the person better, from their stored Sessions. It answers POST
	// (SetSoftCeiling) with 204 once the size is written to ModelsFile.
	RouteSoftCeilings = "/daemon/v1/models/soft-ceilings"
	// RouteScenarios answers GET with the ScenarioList, and POST
	// (NamedScenario) with 204 once the scenario is written to ModelsFile.
	RouteScenarios = "/daemon/v1/scenarios"
	// RouteWorkspaces answers GET with a WorkspaceList of the named
	// Workspaces, problems included, and POST (NewWorkspace) with the
	// WorkspaceInfo of the one it made. A Daemon with no configuration
	// directory has none, and refuses POST.
	RouteWorkspaces = "/daemon/v1/workspaces"
	// RouteWorkspace answers POST (ChangeWorkspace) with the WorkspaceInfo of
	// the Workspace {id} once it is changed, and DELETE with 204 once it is
	// removed: its directory is then a plain folder, and its Sessions go on.
	RouteWorkspace = "/daemon/v1/workspaces/{id}"
	// RouteSchedules answers GET with a ScheduleList.
	RouteSchedules = "/daemon/v1/schedules"
	// RouteSchedule answers DELETE by canceling and removing the schedule {id}.
	RouteSchedule = "/daemon/v1/schedules/{id}"
	// RouteRules answers GET with AtomicRuleList (global + optional ?workspace=...,
	// or with ?everywhere=true those of every named Workspace, of the folders it
	// binds, and of every folder a listed Session works in) and POST (SaveRule)
	// with the saved AtomicRuleInfo.
	RouteRules = "/daemon/v1/rules"
	// RouteRule answers GET with AtomicRuleInfo, POST (SetRuleEnabled) with the
	// updated AtomicRuleInfo, and DELETE with 204.
	RouteRule = "/daemon/v1/rules/{slug}"
	// RouteRuleProposals answers GET with RuleProposalList (optional ?status=pending).
	RouteRuleProposals = "/daemon/v1/rule-proposals"
	// RouteRuleProposalApprove answers POST (ApproveProposal) with ApprovedProposal.
	RouteRuleProposalApprove = "/daemon/v1/rule-proposals/{id}/approve"
	// RouteRuleProposalDismiss answers POST with the dismissed RuleProposal.
	RouteRuleProposalDismiss = "/daemon/v1/rule-proposals/{id}/dismiss"
	// RouteExperimental answers GET with ExperimentalState and POST
	// (SetExperimental) with the updated ExperimentalState.
	RouteExperimental = "/daemon/v1/experimental"
)
