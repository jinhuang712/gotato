// Package testkit provides deterministic doubles for testing Gotato without a
// network provider: scripted, computed and replayed Models, a FakeTool that
// records its uses, an EventRecorder over a Subscription, Session fixtures,
// and the echo and demo Models that the CLI and the reference service use.
//
// # Which fake do I use?
//
//	You want                                          Use
//	a model that answers a fixed sequence of replies  NewFakeModel(Text("a"), Text("b"))
//	a model that calls a tool, then answers           NewFakeModel(ToolCalls(call), Text("done"))
//	the same, and fail if it is called once too often NewReplayModel(...)
//	a model that decides from the request             NewFuncModel (with ToolResults, UserText)
//	the same, with no record of the requests          ModelFunc
//	a model that streams slowly, to cut it mid-way    a FakeModel with Delay set
//	a model that waits until the test lets it go      a FakeModel with Block set
//	a model that fails                                a FakeModel with Err set
//	a model that echoes the prompt (the CLI default)  EchoModel
//	a model that calls DemoEchoTool on "use-tool"     DemoModel
//	a tool that returns a fixed result                NewFakeTool
//	a tool that computes its result                   MustTool
//	every Event of a Session, in order                RecordEvents
//	to wait for something that must happen            Eventually
//
// A Script is the ModelEvents one model call streams. Text and ToolCalls
// build the two common ones, and Call the one tool call of a numbered reply; a
// tool call is
// models.ToolCall{ID: "c1", ToolID: "demo.echo", Arguments: []byte(`{"value":"x"}`)}.
// A FakeModel repeats its last Script once the list ends, so a loop always
// finishes; a ReplayModel fails instead.
package testkit
