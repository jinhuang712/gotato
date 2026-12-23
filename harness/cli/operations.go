package cli

// operation is the shared inventory for dispatch and discovery. Only the
// selected leaf expands its I/O, operands and example in the manual.
type operation struct {
	Path                          string `json:"path"`
	Usage                         string `json:"usage"`
	Summary                       string `json:"summary"`
	effect, fields, example, note string
}

var commonCommands = []operation{
	{"version", "version", "Print the build version and source revision.", "read", "name version revision?", "", "Works offline without starting the daemon."},
	{"status", "status", "Check the local daemon and its active leases.", "read", "pid version leases", "", "Starts a daemon if needed. Use gotato version for build metadata."},
	{"workspace list", "workspace list", "Show named workspaces and their folders.", "read", "workspaces problems?", "", "Use the returned dir with gotato -C."},
	{"workspace create", "workspace create NAME [DIR...]", "Group folders into a named workspace.", "create", "id dir folders", "Docs .", "Folder paths are resolved from the current directory."},
	{"workspace rename", "workspace rename ID NAME", "Rename a workspace without moving its files.", "edit", "id dir name", "\"$id\" 'Design notes'", "Get the workspace ID from workspace list."},
	{"task list", "task list", "List background tasks.", "read", "array", "", "These are background tasks. Use session list for conversations."},
	{"task stop", "task stop ID", "Stop one background task.", "stop", "ok", "\"$id\"", "Use the task ID from task list. Stopping a task cannot undo earlier writes."},
	{"config providers list", "config providers list", "Inspect provider connections.", "read", "providers", "", "Lists connection state without exposing keys."},
	{"config providers add", "config providers add [PROVIDER]", "Connect a catalog entry or add a custom endpoint.", "edit", "id name", "anthropic", "Omit the provider name to read one provider definition from stdin as JSON."},
	{"config providers key", "config providers key set|remove PROVIDER", "Set a key from stdin or remove a saved key.", "edit", "ok", "set anthropic < key.txt", "Supply one nonempty line on stdin for set. Keep keys out of arguments."},
	{"config providers sign-in", "config providers sign-in PROVIDER", "Start a browser sign-in and wait for the result.", "authenticate", "state url?", "chatgpt", "If the first state is pending, open its URL and wait for a second line. Keep sign-in URLs private."},
	{"config providers sign-in-status", "config providers sign-in-status PROVIDER", "Check a browser sign-in already in progress.", "read", "state", "chatgpt", "Returns not_found before sign-in starts. Check connections with config providers list."},
	{"config models list", "config models list [PROVIDER]", "List offered models or one provider's catalog.", "read", "models", "", "With a provider, the result also identifies the provider."},
	{"config models default", "config models default [MODEL]", "Read or change the default model.", "conditional", "default_model", "", "Omit MODEL to read. Passing a provider/model changes the default."},
	{"config models show", "config models show MODEL", "Include a model in the picker.", "edit", "ok", "\"$model\"", "Use provider/model from config models list PROVIDER."},
	{"config models hide", "config models hide MODEL", "Hide a model from the picker.", "edit", "ok", "\"$model\"", "Use provider/model from config models list PROVIDER. Verify with config models list."},
	{"config models soft-ceiling", "config models soft-ceiling [--suggest | MODEL TOKENS]", "Inspect or change compaction thresholds.", "conditional", "models", "--suggest", "No arguments lists thresholds. --suggest reads prior compactions. MODEL TOKENS writes a threshold. Use 0 to reset or -1 to disable."},
	{"config mcp list", "config mcp list", "Inspect configured servers, tools and token estimates.", "read", "servers problems?", "", "Tools come from the last listing. Token costs are estimates."},
	{"config mcp put", "config mcp put", "Add or replace a server definition.", "edit", "name state", "< server.json", "Reads a complete JSON definition from stdin. Replaces the entry with the same name."},
	{"config mcp remove", "config mcp remove SERVER", "Delete a server definition.", "remove", "ok", "notes", "Use config mcp off to keep its settings."},
	{"config mcp on", "config mcp on SERVER", "Enable a configured server.", "edit", "name state", "notes", "Use config mcp check to test its connection."},
	{"config mcp off", "config mcp off SERVER", "Disable a server and keep its settings.", "edit", "name state", "notes", "A run in progress keeps its tools."},
	{"config mcp check", "config mcp check SERVER", "Test a server connection.", "connect", "name state", "notes", "May start a server or contact its URL. A failed connection exits 1."},
	{"config mcp tool", "config mcp tool on|off SERVER TOOL", "Enable or disable one server tool.", "edit", "name state", "off notes search", "Get exact names from config mcp list. Existing runs keep their tools."},
	{"config scenarios list", "config scenarios list", "Inspect the kinds of work a session is spawned for.", "read", "scenarios", "", "Without a preset, a scenario runs on the model and effort of the session that spawns it."},
	{"config scenarios set", "config scenarios set NAME [flags]", "Preset the context, model and effort of a scenario, or add one.", "edit", "ok", "code-review --model \"$model\" --effort high", "A flag left out keeps its value. Use \"\" to clear one. The next spawn uses it."},
	{"config scenarios remove", "config scenarios remove NAME", "Take a scenario away.", "remove", "ok", "translate", "A built-in scenario is disabled. Use config scenarios set to bring it back."},
	{"config experimental", "config experimental [get | set FLAG VALUE]", "Read or toggle experimental Daemon features.", "conditional", "flags problems?", "set remember true", "Omit arguments or pass get to read. Pass set remember true|false to toggle /remember and the remember tool."},
	{"rules list", "rules list [--dir DIR|--everywhere]", "List Gotato atomic rules across global and optional workspace layers.", "read", "rules workspace? problems?", "--dir .", "Global rules always appear; pass --dir to include a folder or named Workspace, or --everywhere for all of them."},
	{"rules show", "rules show SLUG [--scope global|workspace] [--dir DIR]", "Inspect one Gotato atomic rule and its revision.", "read", "key slug layer required priority enabled body revision", "no-emoji", "Defaults to workspace scope when --dir is given, otherwise global."},
	{"rules set", "rules set SLUG [--scope global|workspace] [--dir DIR] [--body TEXT]", "Create or update one Gotato atomic rule.", "edit", "key slug layer required priority enabled revision", "no-emoji --body 'Do not use emoji.'", "Reads Markdown body from stdin when --body is omitted or -. Any other flag left out keeps what an existing rule has."},
	{"rules enable", "rules enable SLUG [--scope global|workspace] [--dir DIR]", "Enable an existing Gotato atomic rule.", "edit", "key slug enabled revision", "no-emoji", "Takes effect on the next Run of any matching session."},
	{"rules disable", "rules disable SLUG [--scope global|workspace] [--dir DIR]", "Disable an existing Gotato atomic rule without deleting it.", "edit", "key slug enabled revision", "no-emoji", "Takes effect on the next Run of any matching session."},
	{"rules delete", "rules delete SLUG [--scope global|workspace] [--dir DIR] [--revision REV]", "Delete a Gotato atomic rule file.", "remove", "ok", "no-emoji", "Pass --revision for optimistic concurrency checking."},
	{"rules proposals list", "rules proposals list [--status pending|approved|dismissed|all]", "List queued rule proposals from the remember tool.", "read", "proposals problems?", "--status pending", "Defaults to pending proposals awaiting approval."},
	{"rules proposals approve", "rules proposals approve ID [--body TEXT] [--priority LEVEL]", "Approve a pending rule proposal and write the rule file.", "edit", "proposal rule", "\"$id\"", "Optional flags override fields before writing. Returns conflict if the file changed on disk."},
	{"rules proposals dismiss", "rules proposals dismiss ID", "Dismiss a pending rule proposal without changing rule files.", "edit", "id status", "\"$id\"", "Get proposal IDs from rules proposals list."},
}

var sessionCommands = []operation{
	{"session list", "session list [--limit N] [--dir DIR] [--search TEXT]", "Find sessions by folder or search text.", "read", "sessions", "--dir . --limit 5", "Read sessions[].id. Inspect with session show or session events. Use --resume ID for an idle session, session message ID to steer active work."},
	{"session show", "session show ID", "Inspect one session and preview its last reply.", "read", "id running pause? last?", "\"$id\"", "pause is pausing or paused while a run is held, and running stays true. The reply preview can be shorter than the original answer."},
	{"session history", "session history ID [--limit N]", "List runs and entry numbers for forking.", "read", "session_id record_epoch head runs", "\"$id\"", "Use runs[].before_seq, end_seq or steps[].seq with session fork --at, or runs[].message_id with --before."},
	{"session events", "session events ID [--after N] [--limit N]", "Read a page of stored events.", "read", "record_epoch head events", "\"$id\" --limit 20", "Page with events[-1].number as --after. Check record_epoch. Stop at head or an empty page. No live follow."},
	{"session context", "session context ID", "Inspect the context for the next model turn.", "read", "session_id approx_tokens request", "\"$id\"", "The next request can include private text. It may differ from earlier requests."},
	{"session message", "session message ID [--kind steer|follow_up|interrupt] [TEXT...]", "Send an instruction to a session.", "send", "queued message_id? text?", "\"$id\" --kind steer 'Focus on tests'", "Put --kind before text. Steer at next turn (default), follow_up after the run, interrupt now. Idle: steer and follow_up start a run. Interrupt requires active work. A queued message can be withdrawn by message_id."},
	{"session withdraw", "session withdraw ID MESSAGE_ID", "Take back a queued message.", "withdraw", "text", "\"$id\" \"$message\"", "Only pending instructions can be withdrawn. Use the message_id from session message."},
	{"session stop", "session stop ID", "Request a stop for the current run.", "stop", "id", "\"$id\"", "Tools may already have changed files. Check session show before continuing."},
	{"session pause", "session pause ID", "Pause the current run and the helpers it depends on.", "pause", "id", "\"$id\"", "Work in flight can finish first. Check pause in session show. Go on with session resume, or end the run with session stop."},
	{"session resume", "session resume ID", "Let a paused run go on where it is.", "resume", "id", "\"$id\"", "Lifts only the pause from session pause. Sends no prompt and starts no run. Check session show. For a new prompt use gotato --resume ID."},
	{"session fork", "session fork ID [--at SEQ|--before MSG] [--cd DIR] [--title TEXT]", "Copy history into a separate session.", "create", "id workspace title", "\"$id\" --at 10", "Use session history ID to find SEQ or MSG. --at cuts mid-Run too. Pass --cd DIR to set the forked session's workspace."},
	{"session rename", "session rename ID TITLE", "Change the title of a session.", "edit", "id", "\"$id\" 'API review'", "The session ID stays the same."},
	{"session workspace", "session workspace ID (--cd DIR | --detach)", "Assign, switch, or detach a session's workspace between runs.", "edit", "id workspace", "\"$id\" --cd .", "Refused while a run is active. Next run delivers scope deltas without breaking cache prefixes."},
}

var preferenceCommands = []operation{
	{"config list", "config list", "Read all Desktop preferences.", "read", "", "", "Includes shortcut bindings and card positions."},
	{"config get", "config get KEY", "Read one preference or a group of settings.", "read", "value", "keymap", "A single key like keymap.send gives a JSON string. Use keymap for all bindings. List keys with config list."},
	{"config set", "config set KEY VALUE [KEY VALUE...]", "Save Desktop preferences together.", "edit", "ok", "theme dark zoom 1.25", "Save config get KEY first. Use config get keymap for bindings. Swap conflicting keys together. Empty unbinds. Read back after writing. Applies on the next launch."},
	{"config reset", "config reset KEY [KEY...]", "Restore the defaults for the selected keys.", "edit", "ok", "keymap.send", "Takes effect on the next launch. Resetting keymap resets every shortcut."},
}

var windowCommands = []operation{
	{"session open", "session open ID", "Show an existing session in Desktop.", "open_window", "session_id", "\"$id\"", "No prompt or run. Get the conversation ID from session list."},
}

// arguments lists positional values, leaving switches to the FlagSet.
func (op operation) arguments() []argument { return operands[op.Path] }

// operands are the positional values of each operation that takes some.
var operands = map[string][]argument{
	"workspace create":                {required("NAME"), {Name: "DIR", Type: "directory", Count: "*"}},
	"workspace rename":                {required("ID"), required("NAME")},
	"task stop":                       {required("ID")},
	"config providers add":            {optional("PROVIDER")},
	"config providers key":            {{Name: "ACTION", Type: "string", Count: "1", Choices: []string{"set", "remove"}}, required("PROVIDER")},
	"config providers sign-in":        {required("PROVIDER")},
	"config providers sign-in-status": {required("PROVIDER")},
	"config models list":              {optional("PROVIDER")},
	"config models default":           {optional("MODEL")},
	"config models show":              {required("MODEL")},
	"config models hide":              {required("MODEL")},
	"config models soft-ceiling":      {{Name: "MODEL TOKENS", Type: "pair", Count: "?"}},
	"config mcp remove":               {required("SERVER")},
	"config mcp on":                   {required("SERVER")},
	"config mcp off":                  {required("SERVER")},
	"config mcp check":                {required("SERVER")},
	"config mcp tool":                 {{Name: "ACTION", Type: "string", Count: "1", Choices: []string{"on", "off"}}, required("SERVER"), required("TOOL")},
	"config scenarios set":            {required("NAME")},
	"config scenarios remove":         {required("NAME")},
	"config experimental":             {optional("ACTION"), optional("FLAG"), optional("VALUE")},
	"rules show":                      {required("SLUG")},
	"rules set":                       {required("SLUG")},
	"rules enable":                    {required("SLUG")},
	"rules disable":                   {required("SLUG")},
	"rules delete":                    {required("SLUG")},
	"rules proposals approve":         {required("ID")},
	"rules proposals dismiss":         {required("ID")},
	"session show":                    {required("ID")},
	"session history":                 {required("ID")},
	"session events":                  {required("ID")},
	"session context":                 {required("ID")},
	"session message":                 {required("ID"), {Name: "TEXT", Type: "text", Count: "*"}},
	"session withdraw":                {required("ID"), required("MESSAGE_ID")},
	"session stop":                    {required("ID")},
	"session pause":                   {required("ID")},
	"session resume":                  {required("ID")},
	"session fork":                    {required("ID")},
	"session rename":                  {required("ID"), required("TITLE")},
	"session workspace":               {required("ID")},
	"config get":                      {required("KEY")},
	"config set":                      {{Name: "KEY VALUE", Type: "pair", Count: "+"}},
	"config reset":                    {{Name: "KEY", Type: "string", Count: "+"}},
	"session open":                    {required("ID")},
}

func required(name string) argument { return argument{Name: name, Type: "string", Count: "1"} }
func optional(name string) argument { return argument{Name: name, Type: "string", Count: "?"} }
