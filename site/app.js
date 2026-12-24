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
  // runs is num with the reading of each run or round under the median.
  const runs = (label, key, show, from, digits) => num(label, key, (v, i) => `${show(v)}<small class="under">${i[from].map((n) => fixed(n, digits)).join(" / ")}</small>`);

  const { desktop, cli_single: single, cli_dozen: dozen, tui, runtime, meta } = data;
  const frames = desktop.frames;
  const spun = byId("desktop", "opencode");
  const isFresh = (item) => item.state === "fresh";
  const STATES = { fresh: "Freshly opened, empty conversation", "in use": "In use during a working day, so not like for like" };

  // byFirst puts items in the order the chart opens with.
  const byFirst = (items, [{ id }]) => items.toSorted((a, b) => a[id] - b[id]);

  const COMPARISONS = {
    desktop: {
      metrics: [
        { id: "footprint_mb", label: "Footprint", show: mb, ratio: true, parts: true },
        { id: "rss_mb", label: "RSS", show: mb, ratio: true },
        { id: "processes", label: "Processes", show: int },
        { id: "idle_cpu_pct", label: "Idle CPU", show: pct },
      ],
      sub: (i) => i.version,
      group: (i) => STATES[i.state],
      columns: [
        stack,
        { label: "State", get: (i) => i.state, text: true },
        num("Processes", "processes", int),
        num("Footprint", "footprint_mb", (v, i) => mb(v) + (i.footprint_parts ? ` <small>(${i.footprint_parts.map((p) => fixed(p.mb, 0)).join(" + ")})</small>` : "")),
        num("RSS", "rss_mb", mb),
        num("Idle CPU", "idle_cpu_pct", (v, i) => (i.note ? `<span class="warned">${pct(v)}*</span>` : pct(v))),
      ],
      notes: [
        `* ${spun.name} ${spun.version}: ${spun.note}`,
      ],
      after: () => {
        const { offscreen, lit_screen: lit } = frames;
        const row = (name, key) => `<tr><th scope="row">${name}</th><td>${fixed(offscreen[key].median, 3)} ms</td><td>${fixed(offscreen[key].p95, 3)} ms</td><td>${fixed(lit[key].median, 2)} ms</td><td>${fixed(lit[key].p95, 2)} ms</td></tr>`;
        return `<div class="card"><h3>Gotato Desktop frames on a ${int(frames.conversation_messages)}-Message conversation</h3>
          <div class="table-scroll" tabindex="0" role="region" aria-label="Frame times"><table>
            <thead><tr><th scope="col"></th><th scope="col">CPU per frame,<br>median</th><th scope="col">CPU per frame,<br>p95</th><th scope="col">Between frames,<br>median</th><th scope="col">Between frames,<br>p95</th></tr></thead>
            <tbody>${row("Streaming", "streaming_ms")}${row("Scrolling", "scrolling_ms")}</tbody></table></div>
          <p class="note">CPU per frame is offscreen work, from ${script(offscreen.command)} on ${esc(offscreen.date)}. The time between frames was read on a lit screen, where the window ran at ${int(lit.fps)} FPS, from ${script(lit.command)} on ${esc(lit.date)}. An idle window drew ${int(offscreen.focused_idle.frames)} frames in ${int(offscreen.focused_idle.seconds)} s for its blinking caret, and ${int(offscreen.unfocused_idle.frames)} when it did not have the keyboard.</p></div>`;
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
        `A bar is the median of ${single.runs} runs, and each circle on it is one run.`,
        "Prompt tokens are summed over the whole task, cached ones included.",
      ],
    },
    cli_dozen: {
      metrics: [
        { id: "peak_rss_mb", label: "Peak RSS", show: mb, ratio: true, runs: "runs_rss" },
        { id: "processes", label: "Processes", show: int },
        { id: "wall_s", label: "Wall time", show: sec, runs: "runs_s" },
      ],
      sub: (i) => `${i.version} · ${i.setup}`,
      columns: [
        stack,
        { label: "Setup", get: (i) => i.setup, text: true },
        runs("Peak RSS, each round", "peak_rss_mb", mb, "runs_rss", 1),
        num("Processes", "processes", int),
        runs("Wall time, each round", "wall_s", sec, "runs_s", 2),
        plain("Refused, each round", "runs_refused", (counts) => counts.join(" / ")),
      ],
      notes: [
        `A bar is the median of ${dozen.rounds} rounds, and each circle on it is one round. The ${dozen.tasks} starts of a round are ${fixed(dozen.stagger_s, 2)} s apart.`,
        `Gotato's Daemon and OpenCode's server are up before the clock starts, and their memory counts: ${mb(byId("cli_dozen", "gotato").idle_rss_mb)} and ${mb(byId("cli_dozen", "opencode").idle_rss_mb)} before the first task.`,
        "Refused counts the tasks whose command reported the provider's limit of calls per minute. Such a command waits, so the wall time of that round says little about it.",
      ],
    },
    tui: {
      lead: `<p class="note callout">Gotato has no terminal interface: it is a command and a native window. The other four are here for reference.</p>`,
      metrics: [
        { id: "footprint_mb", label: "Footprint", show: mb },
        { id: "rss_mb", label: "RSS", show: mb },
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
  function provenance(group) {
    const parts = [`Bold marks the lowest reading of a column. From ${script(group.command)}, ${esc(group.date)}.`];
    if (group.passed) parts.push(`${group.passed} of ${group.total} tasks passed, all on <code>${esc(meta.model)}</code>.`);
    return parts.join(" ");
  }

  // ratioOf is how many times Gotato's own reading an item's is. An app that
  // was in use has none, since Gotato's was fresh.
  function ratioOf(item, own, key) {
    if (!own || (item.state && !isFresh(item))) return "";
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
      group: view.group?.(item),
      open: Boolean(item.state) && !isFresh(item),
    };
  }

  function comparison(id) {
    const group = data[id];
    const view = COMPARISONS[id];
    const panel = $(`#panel-${id}`);
    panel.innerHTML = `${view.lead || ""}
      <div class="card">
        <div class="head"><div data-pick></div><p class="conditions">${esc(group.conditions)}</p></div>
        <div class="bars" data-bars></div>
        ${view.notes.map((note) => `<p class="note">${esc(note)}</p>`).join("")}
      </div>
      <div class="card">${table(`${group.title}, all readings`, byFirst(group.items, view.metrics), view.columns)}
        <p class="note">${provenance(group)}</p></div>
      ${view.after ? view.after() : ""}`;
    const host = $("[data-bars]", panel);
    let metric;
    const own = group.items.find((item) => item.id === "gotato");
    const draw = (grow) => {
      const rows = group.items
        .toSorted((a, b) => isFresh(b) - isFresh(a) || a[metric.id] - b[metric.id])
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
    const { cold_start: start, daemon, desktop_binary: binary, turn_cpu: turn, models } = runtime;
    const day = (reading) => `<span class="whole">${esc(reading.date)}</span>`;
    const tile = (title, value, unit, lines) => `<div class="tile"><h4>${title}</h4><p class="big">${value} <small>${unit}</small></p>${lines.map((line) => `<p>${line}</p>`).join("")}</div>`;
    const [few, , many] = turn.points;
    const twelve = daemon.twelve_sessions;
    const memory = [
      ["Alone, at rest", mb(daemon.idle_rss_mb), daemon],
      ["10 Sessions at rest", mb(daemon.rss_at_10_mb), daemon],
      ["110 Sessions at rest", mb(daemon.rss_at_110_mb), daemon],
      ["Beside the window of Gotato Desktop, at rest", mb(daemon.with_desktop.rss_mb), desktop],
      ["12 Sessions at work, sent over HTTP, at the peak", mb(twelve.peak_rss_mb), twelve],
    ];
    $("#panel-runtime").innerHTML = `
      <p class="note">These are Gotato's own readings, with no other product beside them.</p>
      <div class="tiles">
        ${tile("Cold start of a service", fixed(start.median_ms, 2), "ms", [`From the start of the reference service to its first healthy answer. Three batches: ${start.runs_ms.map((n) => fixed(n, 2)).join(", ")}.`, `<code>${esc(start.command)}</code>, ${day(start)}`])}
        ${tile("12 Sessions at work in a Daemon", fixed(twelve.peak_rss_mb, 1), "MB", [`Peak RSS of one process. It read ${mb(twelve.idle_rss_mb)} before the first task.`, `${script(twelve.command)}, ${day(twelve)}`])}
        ${tile("Each further Session at rest", fixed(daemon.per_idle_session_mb, 3), "MB", [`A Daemon grew from ${mb(daemon.rss_at_10_mb)} with 10 Sessions to ${mb(daemon.rss_at_110_mb)} with 110.`, `${script(daemon.command)}, ${day(daemon)}`])}
        ${tile("Runtime CPU per Turn", `${fixed(few.ms, 3)}–${fixed(many.ms, 3)}`, "ms", [`From ${int(few.messages)} to ${int(many.messages)} Messages in the Session.`, `<code>${esc(turn.command)}</code>, ${day(turn)}`])}
        ${tile("Desktop app", fixed(binary.mb, 1), "MB", [`One signed binary with no cgo holds the window and the Daemon, ${esc(binary.target)}.`, `${script(binary.command)}, ${day(binary)}`])}
        ${tile("Program that only calls a model", fixed(models.stripped_mb, 1), "MB", [`Stripped, with ${int(models.external_deps)} dependencies from outside.`, `${script(models.command)}, ${day(models)}`])}
      </div>
      <div class="pair">
        <div class="card"><h3>Model layer: time of one call</h3><div class="bars" data-wire></div><p class="note">The reply is replayed in memory, so this is the layer's own work with no network in it. From ${script(models.command)}, ${esc(models.date)}.</p></div>
        <div class="card"><h3>Runtime CPU per Turn</h3><div class="bars" data-turn></div><p class="note">The work Gotato adds to a Turn, by the number of Messages in the Session, ${esc(turn.date)}.</p></div>
      </div>
      <div class="card"><h3>Daemon memory by condition</h3>
        <div class="table-scroll" tabindex="0" role="region" aria-label="Daemon memory"><table><thead><tr><th scope="col">Condition</th><th scope="col">RSS</th><th scope="col" class="text">From</th></tr></thead>
        <tbody>${memory.map(([name, rss, from]) => `<tr><th scope="row">${name}</th><td>${rss}</td><td class="text">${script(from.command)}</td></tr>`).join("")}</tbody></table></div></div>`;
    const wire = $("[data-wire]");
    chart(wire, () => barChart(wire, models.wire_us.map((w) => ({ name: w.name, value: w.us, label: `${fixed(w.us, 1)} µs`, own: true })), "Time of one call"));
    const turns = $("[data-turn]");
    chart(turns, () => barChart(turns, turn.points.map((p) => ({ name: `${int(p.messages)} Messages`, value: p.ms, label: `${fixed(p.ms, 3)} ms`, own: true })), "Runtime CPU per Turn"));
  })();

  /* ---------- Methodology ---------- */

  const COMMANDS = [
    [desktop.command, `The desktop apps that are running, over ${desktop.sample_s} s with no input`],
    [single.command, `One file-edit task through each headless command, ${single.runs} runs`],
    [dozen.command, `${dozen.tasks} of these commands at once, ${dozen.rounds} rounds`],
    [tui.command, `Each terminal interface at rest on its prompt, ${tui.sample_s} s`],
    [runtime.daemon.twelve_sessions.command, "12 Sessions at work in one Gotato Daemon, sent over HTTP"],
    ["scripts/desktop-measure.sh", "Gotato's Daemon at rest, its start, and the CPU of a frame"],
    ["scripts/desktop-frames.sh", "The time between the frames of the real window, on a lit screen"],
    ["scripts/models-measure.sh", "The model layer: the size of a program and the time of one call"],
    ["scripts/bench-charts.py", "Draws the figures and the tables of the README from the same dataset"],
  ];
  $("#method").innerHTML = `
    <dl class="facts">
      <div><dt>Machine</dt><dd>${esc(meta.machine)}, ${esc(meta.os)}</dd></div>
      <div><dt>Go</dt><dd>${esc(meta.go)}</dd></div>
      <div><dt>Gotato's code</dt><dd>${esc(meta.commit)}</dd></div>
      <div><dt>Model of every task</dt><dd>${esc(meta.model)}</dd></div>
    </dl>
    <div><h3>Run it yourself</h3>
      <div class="table-scroll" tabindex="0" role="region" aria-label="Commands"><table class="commands"><thead><tr><th scope="col">Command</th><th scope="col">What it reads</th></tr></thead><tbody>
      ${COMMANDS.map(([command, what]) => `<tr><th scope="row">${script(command)}</th><td>${esc(what)}</td></tr>`).join("")}</tbody></table></div></div>
    <div><h3>What to keep in mind</h3><ul class="caveats">
      <li><b>Nobody's settings.</b> Each headless command and each terminal interface started in an empty home, with the provider's key and nothing else. Your own plugins, rules and MCP servers add to these numbers.</li>
      <li><b>One small task.</b> It reads a file and writes one, in about three calls of the model. It shows what a harness costs before the work grows, and says nothing about the quality of long work.</li>
      <li><b>One model, one provider.</b> Wall time holds the provider's answer time. It also limits calls per minute, and a command that meets the limit waits. The table of 12 tasks at once counts these, so look at each round and not at the median alone.</li>
      <li><b>One machine.</b> Every reading comes from one ${esc(meta.machine)}. Expect other absolute numbers elsewhere.</li>
      <li><b>Two memory figures.</b> Footprint is what macOS charges to a process. RSS counts a page that several processes share once for each of them, so a sum over many processes reads higher than the memory they use together. A peak is sampled ten times a second.</li>
      <li><b>Desktop apps in two states.</b> Gotato Desktop, OpenCode Desktop and PI-Desktop had just been opened. Claude Desktop and Codex Desktop were in use during a working day, so their bars are outlines and carry no ratio.</li>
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
