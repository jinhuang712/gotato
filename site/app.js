// Draws the benchmarks, the runtime readings and the methodology, and runs the
// theme switch, the tabs and the copy buttons. The data comes from window.GOTATO_BENCHMARKS
// (data/benchmarks.js). Every number on the page is read from there, so the
// page and the charts of the README cannot disagree.
(() => {
  "use strict";

  const { $, $$, esc, fixed, mb, sec, pct, int, times, tabs, picker, barChart, chart, table, byId } = window.Gotato;
  const data = window.GOTATO_BENCHMARKS;
  const repo = `${data.meta.repository}/blob/main/`;
  // script links a command to the file it runs.
  const script = (command) => {
    const [path, ...args] = command.split(" ");
    return `<a href="${repo}${path}"><code>${esc(path)}</code></a>${args.length ? ` <code>${esc(args.join(" "))}</code>` : ""}`;
  };

  /* ---------- Theme ---------- */

  // remember keeps the theme for the next visit. A browser that blocks storage
  // throws a DOMException, and the choice then lasts for this visit.
  function remember(theme) {
    try {
      localStorage.setItem("gotato-theme", theme);
    } catch (error) {
      if (!(error instanceof DOMException)) throw error;
    }
  }

  const root = document.documentElement;
  const themeButton = $("#theme");
  const nameTheme = () => themeButton.setAttribute("aria-label", `Switch to the ${root.dataset.theme === "dark" ? "light" : "dark"} theme`);
  themeButton.addEventListener("click", () => {
    root.dataset.theme = root.dataset.theme === "dark" ? "light" : "dark";
    remember(root.dataset.theme);
    nameTheme();
  });
  nameTheme();

  /* ---------- The comparison tabs ---------- */

  const stack = { label: "Stack", get: (i) => i.stack, text: true };
  const plain = (label, key, show) => ({ label, get: (i) => i[key], show });
  // num is a plain column whose lowest value is marked as the best.
  const num = (label, key, show) => ({ ...plain(label, key, show), best: true });
  // runs is num with the reading of each run under the median.
  const runs = (label, key, show, from, digits) => num(label, key, (v, i) => `${show(v)}<small class="under">${i[from].map((n) => fixed(n, digits)).join(" / ")}</small>`);

  const { desktop, cli_single: single, cli_dozen: dozen, tui, runtime, meta } = data;
  const frames = desktop.frames;
  const spun = byId("desktop", "opencode");

  const COMPARISONS = {
    desktop: {
      metrics: [
        { id: "footprint_mb", label: "Memory footprint", show: mb, ratio: true, parts: true },
        { id: "rss_mb", label: "Resident RSS", show: mb, ratio: true },
        { id: "processes", label: "Process count", show: int },
        { id: "idle_cpu_pct", label: "Idle CPU", show: pct },
      ],
      sub: (i) => i.version,
      columns: [
        stack,
        { label: "State", get: (i) => i.state, text: true },
        num("Processes", "processes", int),
        num("Footprint", "footprint_mb", (v, i) => mb(v) + (i.footprint_parts ? ` <small>(${i.footprint_parts.map((p) => fixed(p.mb, 0)).join(" + ")})</small>` : "")),
        num("RSS", "rss_mb", mb),
        num("Idle CPU", "idle_cpu_pct", (v, i) => (i.note ? `<span class="warned">${pct(v)}*</span>` : pct(v))),
      ],
      notes: [
        `* ${spun.name} ${spun.version}: its Rune UI process held about 100% of one CPU core for over 2 min while idle. Its opencode-cli sidecar read 0.0%.`,
        "Fresh: newly opened on an empty conversation. Active day: measured as it stood during a day of use. Claude Desktop and Codex Desktop are therefore not strictly like for like with the other three.",
      ],
      after: () => {
        const { offscreen, lit_screen: lit } = frames;
        const row = (name, key) => `<tr><th scope="row">${name}</th><td>${fixed(offscreen[key].median, 3)} ms</td><td>${fixed(offscreen[key].p95, 3)} ms</td><td>${fixed(lit[key].median, 2)} ms</td><td>${fixed(lit[key].p95, 2)} ms</td></tr>`;
        return `<div class="card"><h3>Gotato Desktop frames on a ${int(frames.conversation_messages)}-Message conversation</h3>
          <div class="table-scroll" tabindex="0" role="region" aria-label="Frame times"><table>
            <thead><tr><th scope="col"></th><th scope="col">CPU per frame,<br>median</th><th scope="col">CPU per frame,<br>p95</th><th scope="col">Between frames,<br>median</th><th scope="col">Between frames,<br>p95</th></tr></thead>
            <tbody>${row("Streaming", "streaming_ms")}${row("Scrolling", "scrolling_ms")}</tbody></table></div>
          <p class="note">CPU per frame is offscreen work, from ${script(offscreen.command)} on ${offscreen.date}. The time between frames was read on a lit screen, where the window ran at ${lit.fps} FPS, from ${script(lit.command)} on ${lit.date}. An idle window without focus drew ${offscreen.unfocused_idle.frames} frames and ran ${offscreen.unfocused_idle.bindings} bindings in ${offscreen.unfocused_idle.seconds} s.</p></div>`;
      },
    },
    cli_single: {
      metrics: [
        { id: "peak_rss_mb", label: "Peak RSS", show: mb, ratio: true, runs: "runs_rss" },
        { id: "wall_s", label: "Wall time", show: sec, runs: "runs_s" },
        { id: "prompt_tokens", label: "Prompt tokens", show: int },
      ],
      sub: (i) => `${i.version} · ${i.invocation}`,
      columns: [
        stack,
        runs("Peak RSS, each run", "peak_rss_mb", mb, "runs_rss", 1),
        num("Processes", "processes", int),
        runs("Wall time, each run", "wall_s", sec, "runs_s", 2),
        num("Prompt tokens", "prompt_tokens", int),
        plain("Of them cached", "cached_tokens", int),
        plain("Output tokens", "output_tokens", int),
      ],
      notes: [
        "A bar is the median of 3 runs, and each circle on it is one run.",
        "Prompt tokens are summed over the whole task, cached ones included.",
      ],
    },
    cli_dozen: {
      metrics: [
        { id: "peak_rss_mb", label: "Peak RSS", show: mb, ratio: true },
        { id: "processes", label: "Process count", show: int },
        { id: "wall_s", label: "Wall time", show: sec },
      ],
      sub: (i) => `${i.version} · ${i.setup}`,
      columns: [
        stack,
        { label: "Setup", get: (i) => i.setup, text: true },
        num("Peak RSS", "peak_rss_mb", mb),
        { label: "vs Gotato", get: (i) => i.peak_rss_mb, show: (v, i) => (i.id === "gotato" ? "1×" : times(v, byId("cli_dozen", "gotato").peak_rss_mb)) },
        num("Processes", "processes", int),
        num("Wall time", "wall_s", sec),
        { label: "Passed", get: (i) => i.tasks_done, show: (v) => `${v} of ${dozen.tasks}` },
      ],
      notes: [
        `Gotato's tasks went to its Daemon over HTTP, so its reading holds no client process. The Daemon read ${mb(byId("cli_dozen", "gotato").idle_rss_mb)} before the tasks began.`,
        "OpenCode CLI ran as one private opencode serve with 12 opencode run --server clients. Codex CLI, Claude Code and Pi CLI ran as 12 separate commands.",
      ],
    },
    tui: {
      lead: `<p class="note callout">Gotato intentionally ships no TUI — it provides a headless CLI and a native Desktop app instead. Shown here separately as an ecosystem reference without mixing Gotato Daemon into the TUI bars.</p>`,
      metrics: [
        { id: "footprint_mb", label: "Footprint", show: mb },
        { id: "rss_mb", label: "Resident RSS", show: mb },
      ],
      sub: (i) => `${i.version} · ${i.stack}`,
      columns: [
        stack,
        num("Processes", "processes", int),
        num("Footprint", "footprint_mb", mb),
        num("RSS", "rss_mb", mb),
        num("Idle CPU", "idle_cpu_pct", pct),
      ],
      notes: [],
    },
  };

  // provenance says where the readings of a tab come from and what passed.
  function provenance(id, group) {
    const parts = [`Bold marks the lowest reading of a column. From ${script(group.command)}.`];
    const unit = id === "cli_dozen" ? "tasks" : "runs";
    if (group.passed) parts.push(`${group.passed} of ${group.total} ${unit} passed.`);
    if (id.startsWith("cli")) parts.push(`Every run used <code>${meta.model}</code>.`);
    return parts.join(" ");
  }

  // ratioOf is how many times Gotato's own reading an item's is.
  function ratioOf(item, own, key) {
    if (!own) return "";
    return item === own ? "1×" : times(item[key], own[key]);
  }

  // rowOf is the row of an item in the chart of a metric.
  function rowOf(item, own, metric, view) {
    const value = item[metric.id];
    const warn = metric.id === "idle_cpu_pct" && Boolean(item.note);
    return {
      name: item.name,
      sub: view.sub(item),
      value,
      label: metric.show(value) + (warn ? "*" : ""),
      own: item === own,
      ratio: metric.ratio ? ratioOf(item, own, metric.id) : "",
      warn,
      parts: metric.parts && item.footprint_parts,
      runs: metric.runs && item[metric.runs],
    };
  }

  function comparison(id) {
    const group = data[id];
    const view = COMPARISONS[id];
    const panel = $(`#panel-${id}`);
    panel.innerHTML = `${view.lead || ""}
      <div class="card">
        <div class="head"><div data-pick></div><p class="conditions">${esc(group.conditions)}, ${group.date}</p></div>
        <div data-bars></div>
        ${view.notes.map((note) => `<p class="note">${esc(note)}</p>`).join("")}
      </div>
      <div class="card">${table(`${group.title}, all readings`, group.items, view.columns)}
        <p class="note">${provenance(id, group)}</p></div>
      ${view.after ? view.after() : ""}`;
    const host = $("[data-bars]", panel);
    let metric;
    const own = group.items.find((item) => item.id === "gotato");
    const draw = (grow) => {
      const rows = group.items
        .toSorted((a, b) => a[metric.id] - b[metric.id])
        .map((item) => rowOf(item, own, metric, view));
      barChart(host, rows, `${group.title}, ${metric.label}`, grow);
    };
    chart(host, draw);
    picker($("[data-pick]", panel), "Metric", view.metrics, (key, byPerson) => {
      metric = view.metrics.find((m) => m.id === key);
      draw(byPerson);
    });
  }
  Object.keys(COMPARISONS).forEach(comparison);

  /* ---------- Runtime and models ---------- */

  (() => {
    const { cold_start: start, daemon, desktop_binary: binary, turn_cpu: turn, models, durability } = runtime;
    const tile = (title, value, unit, lines) => `<div class="tile"><h4>${title}</h4><p class="big">${value} <small>${unit}</small></p>${lines.map((line) => `<p>${line}</p>`).join("")}</div>`;
    const [few, , many] = turn.points;
    const memory = [
      ["Alone, idle", daemon.idle_footprint_mb, daemon.idle_rss_mb, script(daemon.command)],
      ["Attached to Gotato Desktop, idle", daemon.with_desktop.footprint_mb, daemon.with_desktop.rss_mb, script(desktop.command)],
      ["With 1 idle Session", daemon.with_one_session.footprint_mb, daemon.with_one_session.rss_mb, script(tui.command)],
    ];
    $("#panel-runtime").innerHTML = `
      <p class="note">These are Gotato's own readings, with no other product beside them.</p>
      <div class="tiles">
        ${tile("Reference service cold start", fixed(start.median_ms, 2), "ms", [`Process start to <code>/healthz</code> 200, median of ${start.runs_ms.map((n) => fixed(n, 3)).join(" / ")}`, `<code>${start.command}</code>, ${start.date}`])}
        ${tile("One idle Session in a Daemon", fixed(daemon.per_idle_session_mb, 3), "MB", [`${mb(daemon.rss_at_10_mb)} at 10 Sessions, ${mb(daemon.rss_at_110_mb)} at 110. It returns to 0 MB once the leases expire.`, daemon.date])}
        ${tile("Runtime CPU per Turn", `${fixed(few.ms, 3)}–${fixed(many.ms, 3)}`, "ms", [`${few.messages} to ${int(many.messages)} Messages in the Session`, turn.date])}
        ${tile("Desktop binary", fixed(binary.mb, 1), "MB", [`Signed, zero cgo, ${binary.target}. Its Daemon is ready in ${fixed(daemon.ready_ms, 2)} ms.`, binary.date])}
        ${tile("Model layer alone", fixed(models.stripped_mb, 1), `MB / ${models.external_deps} deps`, [`Stripped binary: ${models.repo_packages} packages of this repository, ${models.external_deps} from outside`, models.date])}
        ${tile("Long Session", int(durability.turns), "Turns", ["The long-Session workload and its crash replay are verified."])}
      </div>
      <div class="pair">
        <div class="card"><h3>Model layer: time of one call</h3><div data-wire></div><p class="note">The reply is replayed in memory, so this is the layer's own work with no network in it. From ${script(models.command)}, ${models.date}.</p></div>
        <div class="card"><h3>Runtime CPU per Turn</h3><div data-turn></div><p class="note">The work Gotato adds to a Turn, by the number of Messages in the Session, ${turn.date}.</p></div>
      </div>
      <div class="card"><h3>Daemon memory by condition</h3>
        <div class="table-scroll" tabindex="0" role="region" aria-label="Daemon memory"><table><thead><tr><th scope="col">Condition</th><th scope="col">Footprint</th><th scope="col">RSS</th><th scope="col" class="text">Script</th></tr></thead>
        <tbody>${memory.map(([name, foot, rss, from]) => `<tr><th scope="row">${name}</th><td>${mb(foot)}</td><td>${mb(rss)}</td><td class="text">${from}</td></tr>`).join("")}</tbody></table></div></div>`;
    const wire = $("[data-wire]");
    chart(wire, () => barChart(wire, models.wire_us.map((w) => ({ name: w.name, value: w.us, label: `${fixed(w.us, 1)} µs`, own: true })), "Time of one call"));
    const turns = $("[data-turn]");
    chart(turns, () => barChart(turns, turn.points.map((p) => ({ name: `${int(p.messages)} Messages`, value: p.ms, label: `${fixed(p.ms, 3)} ms`, own: true })), "Runtime CPU per Turn"));
  })();

  /* ---------- Hero figures ---------- */

  const FIGURES = {
    desktop: fixed(byId("desktop", "gotato").footprint_mb, 0),
    dozen: fixed(byId("cli_dozen", "gotato").peak_rss_mb, 1),
    start: fixed(runtime.cold_start.median_ms, 2),
    deps: String(runtime.models.external_deps),
  };
  for (const node of $$("[data-figure]")) node.textContent = FIGURES[node.dataset.figure];

  /* ---------- Methodology ---------- */

  const COMMANDS = [
    [desktop.command, `Desktop apps: ${desktop.sample_s} s idle sample of each running app`],
    [single.command, `Headless CLIs: one file-edit task, ${single.runs} runs each`],
    [dozen.command, `Headless CLIs: ${dozen.tasks} of the same task at once, one round each`],
    [tui.command, `TUIs: ${tui.sample_s} s idle sample in a clean 120x40 PTY, with no model call`],
    ["scripts/desktop-measure.sh", "Gotato Daemon memory, start, and offscreen frame cost"],
    ["scripts/desktop-frames.sh", "Time between frames of the real window, on a lit screen"],
    ["scripts/models-measure.sh", "Model layer: binary size and the time of one call"],
    ["scripts/bench-charts.py", "Draws the charts of the README from the same dataset"],
  ];
  $("#method").innerHTML = `
    <dl class="facts">
      <div><dt>Machine</dt><dd>${meta.machine}, ${meta.os}</dd></div>
      <div><dt>Go</dt><dd>${meta.go}</dd></div>
      <div><dt>Gotato commit</dt><dd>${meta.commit}</dd></div>
      <div><dt>Model of every CLI run</dt><dd>${meta.model}</dd></div>
    </dl>
    <div><h3>Run it yourself</h3>
      <div class="table-scroll" tabindex="0" role="region" aria-label="Commands"><table class="commands"><thead><tr><th scope="col">Command</th><th scope="col">What it reads</th></tr></thead><tbody>
      ${COMMANDS.map(([command, what]) => `<tr><th scope="row">${script(command)}</th><td>${what}</td></tr>`).join("")}</tbody></table></div></div>
    <div><h3>What to keep in mind</h3><ul class="caveats">
      <li><b>One model.</b> Every headless CLI ran on <code>${meta.model}</code>, so a difference in tokens or time comes from the harness and from the provider's load at that moment. The TUI readings made no model call.</li>
      <li><b>One machine.</b> All readings come from one ${meta.machine}. Expect other absolute numbers elsewhere.</li>
      <li><b>Two memory figures.</b> Footprint is what macOS charges to a process. RSS counts a page shared by several processes once for each of them, so a sum over many processes reads higher than the memory they use together. Peak RSS is sampled ten times a second.</li>
      <li><b>State of the desktop apps.</b> Gotato Desktop, OpenCode Desktop and PI-Desktop were freshly opened on an empty conversation. Claude Desktop and Codex Desktop were measured in their active-day state, so they are not strictly like for like with the other three.</li>
      <li><b>12 at once.</b> The starts are ${fixed(dozen.stagger_s, 2)} s apart, and each CLI ran one round, so its wall time is a single reading. Gotato's Sessions were started over the HTTP API of its Daemon, and OpenCode CLI's reading includes its 12 clients.</li>
      <li><b>Dates.</b> Readings are of ${meta.date}, except the Turn CPU (${runtime.turn_cpu.date}) and the lit-screen frames (${frames.lit_screen.date}).</li>
    </ul></div>`;

  /* ---------- Copy buttons ---------- */

  // copied puts text on the clipboard and says whether the browser let it: it
  // may have no clipboard, or refuse this page with a DOMException.
  async function copied(content) {
    if (!navigator.clipboard) return false;
    try {
      await navigator.clipboard.writeText(content);
      return true;
    } catch (error) {
      if (!(error instanceof DOMException)) throw error;
      return false;
    }
  }

  document.addEventListener("click", async (event) => {
    const button = event.target.closest(".copy");
    if (!button) return;
    const code = $("code", button.parentElement);
    if (await copied(code.textContent)) {
      button.textContent = "Copied";
    } else {
      getSelection().selectAllChildren(code);
      button.textContent = "Selected";
    }
    setTimeout(() => { button.textContent = "Copy"; }, 1600);
  });

  for (const list of $$("[data-tabs]")) tabs(list);
})();
