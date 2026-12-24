// Draws one card per harness: what it read in every mode it has, and where
// each reading stands among the others. The places are worked out from the
// dataset, so a new measurement cannot leave an old claim on the page.
(() => {
  "use strict";

  const { $, esc, fixed, mb, sec, pct, int, byId, place } = window.Gotato;
  const { cli_dozen: dozen, runtime } = window.GOTATO_BENCHMARKS;

  const ORDINALS = ["", "1st", "2nd", "3rd", "4th", "5th"];
  // figure writes one reading and its place. Only fresh desktop apps are held
  // against each other, so one that was in use has no place.
  function figure(group, item, [key, label, show]) {
    const warned = key === "idle_cpu_pct" && item.note;
    const value = warned ? `<span class="warned">${show(item[key])}</span>` : show(item[key]);
    const used = item.state && item.state !== "fresh";
    const peers = window.GOTATO_BENCHMARKS[group].items.filter((other) => other.state === item.state);
    const at = place(peers, key, item);
    const where = used ? "in use" : `${ORDINALS[at]} of ${peers.length}`;
    return `<div><dt>${label}</dt><dd>${value}<small${!used && at === 1 ? ' class="first"' : ""}>${where}</small></dd></div>`;
  }

  const MODES = [
    {
      group: "desktop", title: "Desktop app, at rest",
      about: (i) => `${i.name} ${i.version}, ${i.stack}`,
      read: [["footprint_mb", "Footprint", mb], ["processes", "Processes", int], ["idle_cpu_pct", "Idle CPU", pct]],
    },
    {
      group: "cli_single", title: "Headless, 1 task",
      about: (i) => `${i.invocation}, ${i.version}, ${i.stack}`,
      read: [["peak_rss_mb", "Peak RSS", mb], ["wall_s", "Wall time", sec], ["prompt_tokens", "Prompt tokens", int]],
    },
    {
      group: "cli_dozen", title: "Headless, 12 tasks at once",
      about: (i) => i.setup,
      read: [["peak_rss_mb", "Peak RSS", mb], ["wall_s", "Wall time", sec], ["processes", "Processes", int]],
    },
    {
      group: "tui", title: "Terminal interface, at rest",
      about: (i) => `${i.name} ${i.version}, ${i.stack}`,
      read: [["footprint_mb", "Footprint", mb], ["processes", "Processes", int], ["idle_cpu_pct", "Idle CPU", pct]],
    },
  ];

  const each = (id) => `${fixed(byId("cli_dozen", id).peak_rss_mb / dozen.tasks, 0)} MB`;
  const twelve = runtime.daemon.twelve_sessions;
  const spun = byId("desktop", "opencode");
  const PROFILES = [
    { id: "gotato", name: "Gotato", shape: `One Daemon runs every Session, and each command is a small client of it. A service that sends its tasks over HTTP needs no client: 12 Sessions at work then peak at ${mb(twelve.peak_rss_mb)} in one process.` },
    { id: "claude", name: "Claude", shape: `Each command is a whole Claude Code in a Bun binary, so 12 tasks are 12 of them, about ${each("claude")} each.` },
    { id: "codex", name: "Codex", shape: `Each command is a whole Codex with helper processes of its own, so 12 tasks are 12 of them, about ${each("codex")} each.` },
    { id: "opencode", name: "OpenCode", shape: `One server can run every Session, and each client is a Bun process of its own. On the desktop, the window of ${esc(spun.version)} kept a CPU core busy with no input.` },
    { id: "pi", name: "Pi", shape: `Each command is a whole Pi in a Node.js process, so 12 tasks are 12 of them, about ${each("pi")} each.` },
  ];

  function block(mode, id) {
    const item = byId(mode.group, id);
    if (!item) return "";
    const figures = mode.read.map((read) => figure(mode.group, item, read)).join("");
    return `<section class="mode"><h4>${mode.title}</h4><p>${esc(mode.about(item))}</p><dl>${figures}</dl></section>`;
  }

  $("#profiles").innerHTML = PROFILES.map(({ id, name, shape }) => `<article class="card profile${id === "gotato" ? " own" : ""}">
      <h3>${name}</h3>
      <p class="shape">${shape}</p>
      <div class="modes">${MODES.map((mode) => block(mode, id)).join("")}</div>
    </article>`).join("");
})();
