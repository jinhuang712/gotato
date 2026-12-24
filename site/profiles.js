// Draws one card per harness: what it ships, what it read in every mode, where
// it does well and where its cost comes from.
(() => {
  "use strict";

  const { $, esc, fixed, mb, sec, pct, int, times, byId } = window.Gotato;
  const { desktop, cli_dozen: dozen } = window.GOTATO_BENCHMARKS;

  const of = (id) => ({ app: byId("desktop", id), one: byId("cli_single", id), many: byId("cli_dozen", id), tui: byId("tui", id) });
  const G = of("gotato"), C = of("claude"), X = of("codex"), O = of("opencode"), P = of("pi");
  const each = (item) => `${fixed(item.peak_rss_mb / dozen.tasks, 0)} MB`;
  const part = (app, i) => mb(app.footprint_parts[i].mb);

  const PROFILES = [
    {
      name: "Gotato", id: "gotato",
      good: [
        `Lowest memory in all three categories it enters: ${mb(G.app.footprint_mb)} as a desktop app, ${mb(G.one.peak_rss_mb)} for one task and ${mb(G.many.peak_rss_mb)} for 12 at once.`,
        `12 Sessions share one Daemon process, which grew from ${mb(G.many.idle_rss_mb)} idle to ${mb(G.many.peak_rss_mb)} at its peak.`,
        `Shortest median wall time for one task, ${sec(G.one.wall_s)}.`,
      ],
      cost: [
        `${int(G.one.prompt_tokens)} prompt tokens for one task, ${times(G.one.prompt_tokens, P.one.prompt_tokens)} those of Pi CLI ${P.one.version}.`,
        `12 tasks at once took ${sec(G.many.wall_s)}, behind Pi CLI (${sec(P.many.wall_s)}) and Claude Code (${sec(C.many.wall_s)}).`,
        `The window holds ${part(G.app, 0)} of the desktop app's ${mb(G.app.footprint_mb)}, and the Daemon ${part(G.app, 1)}.`,
      ],
    },
    {
      name: "Claude", id: "claude",
      good: [
        `Claude Code reads ${mb(C.one.peak_rss_mb)} for one task in one process, the lowest peak RSS after Gotato.`,
        `12 tasks at once in ${sec(C.many.wall_s)}, second to Pi CLI.`,
        `Its TUI rests at a ${mb(C.tui.footprint_mb)} footprint.`,
      ],
      cost: [
        `${int(C.one.prompt_tokens)} prompt tokens for one task, the most of the five CLIs, ${int(C.one.cached_tokens)} of them cached.`,
        `Each task brings a runtime of its own: 12 at once read ${mb(C.many.peak_rss_mb)}, about ${each(C.many)} a task.`,
        `Claude Desktop is an Electron app of ${C.app.processes} processes, measured in its active-day state.`,
      ],
    },
    {
      name: "Codex", id: "codex",
      good: [
        `Codex TUI has the smallest footprint of the four TUIs, ${mb(X.tui.footprint_mb)}, at ${pct(X.tui.idle_cpu_pct)} idle CPU.`,
        `The largest cached share of its prompt, ${fixed((X.one.cached_tokens / X.one.prompt_tokens) * 100, 0)}% of ${int(X.one.prompt_tokens)} tokens.`,
      ],
      cost: [
        `Codex CLI starts ${X.one.processes} processes for one task and ${X.many.processes} for 12 at once.`,
        `The longest median wall time for one task, ${sec(X.one.wall_s)}.`,
        `Codex Desktop runs ${X.app.processes} processes at a ${mb(X.app.footprint_mb)} footprint, measured in its active-day state.`,
      ],
    },
    {
      name: "OpenCode", id: "opencode",
      good: [
        `OpenCode Desktop has the smallest footprint after Gotato Desktop, ${mb(O.app.footprint_mb)} in ${O.app.processes} processes. Its Rust and Rune UI holds ${part(O.app, 0)} of it.`,
        "One opencode serve can take many clients, so 12 tasks need one server.",
      ],
      cost: [
        `The Bun opencode-cli sidecar holds ${part(O.app, 1)} of the desktop footprint.`,
        `The Rune UI process of ${O.app.version} kept a CPU core busy while idle: <span class="warned">${pct(O.app.idle_cpu_pct)}</span> over ${desktop.sample_s} s.`,
        `OpenCode CLI peaks at ${mb(O.one.peak_rss_mb)} for one task, and 12 at once took ${sec(O.many.wall_s)}, the most in both.`,
      ],
    },
    {
      name: "Pi", id: "pi",
      good: [
        `Pi CLI sends the fewest prompt tokens for one task, ${int(P.one.prompt_tokens)}.`,
        `The fastest at 12 tasks at once, ${sec(P.many.wall_s)}.`,
        `Its TUI reads ${pct(P.tui.idle_cpu_pct)} idle CPU.`,
      ],
      cost: [
        `Each task is a Node.js process of its own: 12 at once read ${mb(P.many.peak_rss_mb)}, about ${each(P.many)} a task.`,
        `PI-Desktop is an Electron app of ${P.app.processes} processes: ${mb(P.app.footprint_mb)} footprint, ${mb(P.app.rss_mb)} RSS.`,
      ],
    },
  ];

  $("#profiles").innerHTML = PROFILES.map((profile) => {
    const { app, one, many, tui: term } = of(profile.id);
    const own = profile.id === "gotato";
    const ships = [app, one, term].filter(Boolean).map((item) => `<li><b>${esc(item.name)}${item === one && own ? " CLI" : ""}</b> ${esc(item.version)}, ${esc(item.stack)}</li>`);
    if (own) ships.push("<li><b>No TUI</b></li>");
    const row = (mode, memory, processes, time) => `<tr><th scope="row">${mode}</th><td>${memory}</td><td>${processes}</td><td>${time}</td></tr>`;
    const rows = [
      row("Desktop, idle <small>footprint</small>", mb(app.footprint_mb), app.processes, `${pct(app.idle_cpu_pct)} CPU`),
      row("CLI, 1 task <small>peak RSS</small>", mb(one.peak_rss_mb), one.processes, sec(one.wall_s)),
      row("CLI, 12 at once <small>peak RSS</small>", mb(many.peak_rss_mb), many.processes, sec(many.wall_s)),
    ];
    if (term) rows.push(row("TUI, idle <small>footprint</small>", mb(term.footprint_mb), term.processes, `${pct(term.idle_cpu_pct)} CPU`));
    const list = (points) => `<ul class="points">${points.map((point) => `<li>${point}</li>`).join("")}</ul>`;
    return `<article class="card profile${own ? " own" : ""}"><h3>${profile.name}</h3><div class="body">
      <div><ul class="ships">${ships.join("")}</ul></div>
      <table><thead><tr><th scope="col">Mode</th><th scope="col">Memory</th><th scope="col">Processes</th><th scope="col">Time or CPU</th></tr></thead><tbody>${rows.join("")}</tbody></table>
      <div><h4>Where it does well</h4>${list(profile.good)}</div>
      <div><h4>Where its cost comes from</h4>${list(profile.cost)}</div>
    </div></article>`;
  }).join("");
})();
