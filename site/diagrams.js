// Draws the four architecture diagrams. Each has cases a person can pick, and
// each case lights the path it takes and says what happens in it.
(() => {
  "use strict";

  const { $, $$ } = window.Gotato;

  const ENTITIES = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" };
  const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ENTITIES[c]);

  // An element of a diagram names the cases it belongs to: hot (the durable
  // path), bad (a conflict or a crash), ghost (not reached) or only (drawn in
  // no other case). "*" is every case.
  const cases = (o) => ["hot", "bad", "ghost", "only"].filter((k) => o[k]).map((k) => ` data-${k}="${o[k]}"`).join("");
  // line writes one line around x. Its options are a class, an anchor and the
  // cases it belongs to; note is a line that starts at x.
  const line = (x, y, content, { cls = "", anchor = "middle", ...o } = {}) => `<text x="${x}" y="${y}" class="${cls}" text-anchor="${anchor}"${cases(o)}>${esc(content)}</text>`;
  const note = (x, y, content, o) => line(x, y, content, { anchor: "start", ...o });
  // box draws a rounded box at [x, y, width, height]; its lines are
  // [text, class, cases?], centered.
  const box = ([x, y, w, h], lines, o = {}) => {
    const slots = lines.filter((l) => !l[2]).length + (lines.some((l) => l[2]) ? 1 : 0);
    let slot = 0;
    const top = y + h / 2 - (slots - 1) * 10 + 5;
    const body = lines.map(([content, cls, when]) => {
      const at = when ? slots - 1 : slot++;
      return line(x + w / 2, top + at * 20, content, { cls, ...when });
    }).join("");
    return `<g${cases(o)}><rect class="base" x="${x}" y="${y}" width="${w}" height="${h}" rx="8"/><rect class="box" x="${x}" y="${y}" width="${w}" height="${h}" rx="8"/>${body}</g>`;
  };
  // arrow draws a line through points with a tip at its end.
  const arrow = (points, o = {}) => {
    const [x2, y2] = points.at(-1);
    const [x1, y1] = points.at(-2);
    const angle = Math.atan2(y2 - y1, x2 - x1);
    const at = (back, side) => `${(x2 - back * Math.cos(angle) - side * Math.sin(angle)).toFixed(1)} ${(y2 - back * Math.sin(angle) + side * Math.cos(angle)).toFixed(1)}`;
    const shaft = points.map(([x, y], i) => `${i ? "L" : "M"}${x} ${y}`).join("");
    return `<g class="arrow${o.dash ? " dash" : ""}"${cases(o)}><path class="shaft" d="${shaft}"/><path class="tip" d="M${at(0, 0)}L${at(9, 4.5)}L${at(9, -4.5)}Z"/></g>`;
  };
  const step = (x, y, n, only) => `<g class="arrow step" data-hot="*" data-only="${only}"><circle cx="${x}" cy="${y}" r="10"/>${line(x, y + 4, n)}</g>`;

  const DIAGRAMS = {
    durability: {
      pick: "Crash point",
      height: 330,
      label: "One Turn, written Step by Step to the Record before each act",
      terms: ["In the Record", "Lost", "The next Instance"],
      cases: [
        { id: "none", label: "No crash", text: ["Every Step, as Facts that rebuild the Session and Log entries that tell what happened.", "Nothing.", "Loads from the last Checkpoint, so a long Session opens as fast as a new one."] },
        { id: "before", label: "Before the model call", text: ["The user's Message and the start of the reply.", "No text, since none had streamed.", "Ends the Run as failed, with the cause interrupted."] },
        { id: "stream", label: "While the reply streams", text: ["The parts kept so far, one every second or every 4 KiB.", "At most the text since the last part.", "Keeps the parts as a Cut-off reply, with a notice that it was cut."] },
        { id: "between", label: "Before the tools", text: ["The whole reply, with the tool calls it asked for.", "Nothing that was said.", "Answers those calls as not run, since none of them started."] },
        { id: "tool", label: "While a tool runs", text: ["The reply, and the fact that the tool started.", "The tool's result.", "Answers the call as outcome unknown. It does not run the tool again on its own."] },
        { id: "after", label: "After the results", text: ["The reply and its Tool Results, in the order the model asked for them.", "Nothing.", "Ends the Run as interrupted. A new Message goes on from the full history."] },
      ],
      draw() {
        const order = ["before", "stream", "between", "tool", "after"];
        const x = (i) => 20 + i * 184;
        const w = 166;
        // A crash at place c leaves everything past column reach[c] undone.
        const reached = { before: [0, 0], stream: [1, 1], between: [2, 2], tool: [4, 3], after: [4, 4] };
        const ghost = (i, lane) => order.filter((c) => i > reached[c][lane]).join(" ");
        const hot = (i) => ["none", ...order.filter((c) => i <= reached[c][1])].join(" ");
        const acts = [
          [["Build the Context", "t"], ["from the Record"]],
          [["Call the model", "t"], ["the reply streams"]],
          [["Reply complete", "t"], ["text and tool calls"]],
          [["Take a tool group", "t"], ["from the calls"]],
          [["Run the tools", "t"], ["commit in order"]],
        ];
        const entries = [
          [["context_built", "m"], ["reply_started", "m"]],
          [["reply_part_kept", "m"], ["every 1 s or 4 KiB"]],
          [["reply_ended", "m"], ["the whole reply"]],
          [["tool_started", "m"], ["once per group"]],
          [["tool_result_committed", "m"], ["one per call"]],
        ];
        const bandX = { before: 186, stream: 321, between: 554, tool: 871, after: 926 };
        let out = `<rect class="area" x="6" y="188" width="930" height="134" rx="8"/>`;
        for (const c of order) {
          out += `<g data-only="${c}"><rect class="band" x="${bandX[c]}" y="22" width="18" height="300"/><path class="band-line" d="M${bandX[c] + 9} 22V322"/><g class="bad">${line(Math.min(bandX[c] + 9, 930), 14, "crash")}</g></g>`;
        }
        acts.forEach((lines, i) => { out += box([x(i), 32, w, 64], lines, { ghost: ghost(i, 0) }); });
        entries.forEach((lines, i) => {
          out += box([x(i), 204, w, 78], lines, { hot: hot(i), ghost: ghost(i, 1) });
          out += arrow([[x(i) + 48, 96], [x(i) + 48, 204]], { hot: hot(i), ghost: ghost(i, 1) });
          out += note(x(i) + 57, 150, "write", { ghost: ghost(i, 1) });
          if (i < 4 && i !== 1) out += arrow([[x(i) + 134, 204], [x(i + 1) + 20, 96]], { hot: hot(i + 1), ghost: ghost(i + 1, 0) });
        });
        out += arrow([[x(1) + w, 64], [x(2), 64]], { ghost: ghost(2, 0) });
        return out + note(20, 308, "Record in the Store", { cls: "t" });
      },
    },

    fences: {
      pick: "Case",
      height: 336,
      label: "An Append passes the Record epoch and the log position before it is stored",
      terms: ["What happens", "Why it holds", "The writer then"],
      cases: [
        { id: "holds", label: "The writer holds its Claim", text: ["The epoch matches and 41 is still the last position, so all three Entries land.", "The batch is one conditional write. A database maps it to a unique key on Session and position.", "Publishes the Events, only after the write that holds them."] },
        { id: "stale", label: "A paused writer wakes up", text: ["Instance B took the Session over while A was paused, and its Claim sits at 42. A's write after 41 finds the position taken.", "A Claim is an Entry too, so a writer that lost its own always writes to a taken position. It needs no lock and no timeout.", "Stops at its first failed write, and its warm copy is dropped."] },
        { id: "recreated", label: "The Record was created again", text: ["The Session was deleted and its ID used again, so the stored epoch is E2 and A's write names E1.", "The epoch is compared first, so A is refused even when the new log is as long as the old one.", "Stops. It cannot write into the new Record of the same ID."] },
      ],
      draw() {
        let out = note(20, 50, "Record log", { cls: "t" });
        [39, 40, 41, 42, 43, 44].forEach((n, i) => {
          out += `<g data-only="holds stale">${box([130 + i * 62, 24, 54, 42], [[String(n), "m"]], i > 2 ? { hot: "*" } : {})}</g>`;
        });
        [1, 2, 3].forEach((n, i) => {
          out += `<g data-only="recreated">${box([130 + i * 62, 24, 54, 42], [[String(n), "m"]], { hot: "*" })}</g>`;
        });
        out += note(514, 50, "42 to 44 land in one write", { only: "holds" });
        out += note(514, 50, "42 is the Claim of Instance B", { only: "stale" });
        out += note(328, 50, "epoch E2, a new log that starts at 1", { only: "recreated" });

        out += box([20, 112, 220, 100], [["Writer on Instance A", "t"], ["Append(after=41, E1)", "m"], ["Entries 42 to 44"]]);
        out += box([300, 112, 176, 100], [["Fence 1: epoch", "t"], ["Is E1 the epoch"], ["of the stored Record?"]], { hot: "holds stale", bad: "recreated" });
        out += box([536, 112, 176, 100], [["Fence 2: position", "t"], ["Is 41 the last"], ["position of the log?"]], { hot: "holds", bad: "stale", ghost: "recreated" });
        out += box([772, 112, 168, 100], [["Stored", "t"], ["the whole batch"], ["or none of it"]], { hot: "holds", ghost: "stale recreated" });
        out += arrow([[240, 162], [300, 162]], { hot: "*" });
        out += arrow([[476, 162], [536, 162]], { hot: "holds stale", ghost: "recreated" });
        out += arrow([[712, 162], [772, 162]], { hot: "holds", ghost: "stale recreated" });
        out += arrow([[388, 212], [388, 262]], { bad: "recreated", ghost: "holds stale" });
        out += arrow([[624, 212], [624, 262]], { bad: "stale", ghost: "holds recreated" });
        out += box([300, 262, 176, 60], [["ErrNotFound", "m"], ["that Record is gone"]], { bad: "recreated", ghost: "holds stale" });
        out += box([536, 262, 176, 60], [["ErrConflict", "m"], ["the position is taken"]], { bad: "stale", ghost: "holds recreated" });
        return out;
      },
    },

    liveness: {
      pick: "Case",
      height: 390,
      label: "One Liveness row per Instance decides whether all of its Claims hold",
      terms: ["What happens", "What it costs", "Who writes s1"],
      cases: [
        { id: "alive", label: "Both Instances are alive", text: ["Each Instance renews one row every third of its TTL, by the Store's clock. The TTL is 10 s by default. Its Claims hold while the row lives.", "One write per Instance and beat, however many Sessions it holds.", "A. A new Run for a busy s1 that lands on B waits up to 5 s by default, then gets busy with retry_after_ms."] },
        { id: "crash", label: "Instance A crashes", text: ["The row of A runs out, and every Claim that names A is dead at once. Nothing has to walk the Sessions to free them.", "One expiry, at most one TTL after the last beat.", "B, as soon as a request for s1 reaches it. It ends the open Run as failed, with the cause interrupted."] },
        { id: "late", label: "Instance A wakes up late", text: ["The next beat of A gets ErrExpired, because an expired row never comes back.", "A registers under a new name and drops its warm copies.", "B. A's own guard refuses a write once its last beat is too old, and an Append that got past it would meet ErrConflict."] },
      ],
      draw() {
        let out = `<rect class="area" x="330" y="8" width="300" height="374" rx="8"/>`;
        out += note(346, 34, "Store", { cls: "t" });
        out += note(346, 62, "Liveness rows, one per Instance");
        out += note(346, 192, "Records, each with its Claim");
        const row = (y, lines, o) => box([346, y, 268, 40], lines, o);
        out += row(74, [["A: alive", "", { only: "alive" }], ["A: expired", "", { only: "crash late" }]], { hot: "alive", bad: "crash late" });
        out += row(122, [["B: alive"]], { hot: "*" });
        out += row(204, [["s1: Claim of A, Epoch 1", "", { only: "alive" }], ["s1: Claim of B, Epoch 2", "", { only: "crash late" }]], { hot: "*" });
        out += row(252, [["s2: Claim of A, Epoch 1", "", { only: "alive" }], ["s2: Claim of A, dead", "", { only: "crash late" }]], { hot: "alive", ghost: "crash late" });
        out += row(300, [["s3: Claim of A, Epoch 1", "", { only: "alive" }], ["s3: Claim of A, dead", "", { only: "crash late" }]], { hot: "alive", ghost: "crash late" });
        out += note(346, 366, "One row covers every Claim of its Instance");

        out += box([20, 66, 200, 92], [["Instance A", "t"], ["writes s1, s2 and s3", "", { only: "alive" }], ["crashed", "", { only: "crash" }], ["back from a long pause", "", { only: "late" }]], { bad: "crash" });
        out += box([740, 66, 200, 92], [["Instance B", "t"], ["serves other Sessions", "", { only: "alive" }], ["gets a request for s1", "", { only: "crash" }], ["the writer of s1", "", { only: "late" }]]);
        out += arrow([[220, 94], [346, 94]], { hot: "alive", ghost: "crash", bad: "late" });
        out += line(276, 84, "beat", { only: "alive crash" });
        out += arrow([[740, 142], [614, 142]], { hot: "*" });
        out += line(684, 132, "beat");
        out += arrow([[120, 158], [120, 224], [346, 224]], { hot: "alive", ghost: "crash", bad: "late" });
        out += note(130, 214, "Append", { only: "alive crash" });
        out += `<g class="bad" data-only="late">${line(274, 84, "ErrExpired", { cls: "m" })}${note(130, 214, "ErrConflict", { cls: "m" })}</g>`;
        out += arrow([[840, 158], [840, 224], [614, 224]], { hot: "crash late", only: "crash late" });
        out += line(830, 214, "claims s1", { anchor: "end", only: "crash" });
        out += line(830, 214, "Append", { anchor: "end", only: "late" });
        return out;
      },
    },

    reroute: {
      pick: "Path",
      height: 400,
      label: "How a request for a Session reaches its writer from any Instance",
      terms: ["When", "What happens", "What the client sees"],
      cases: [
        { id: "all", label: "All paths", text: ["Any Instance may get any request for s1.", "Routing only saves a hop. The conditional writes of the Store keep one writer, whichever way a request came.", "An answer, or a refusal that says whether the request ran."] },
        { id: "hit", label: "The hash hits the writer", text: ["The load balancer hashes the session-id header and reaches A.", "A takes the message into its live Session and writes it to the Store.", "The answer of A."] },
        { id: "forward", label: "B forwards to A", text: ["The hash missed, and the service has turned forwarding on.", "B reads that A holds s1, checks that the address of A is allowed, and sends the same request there once.", "The answer of A, relayed by B. A forwarded request is never forwarded again."] },
        { id: "refuse", label: "B names the writer", text: ["The hash missed, and forwarding is off.", "B answers 409 not_writer, marked as not run, with the address of A in the Gotato-Writer header.", "A refusal that is safe to send again to A, since nothing ran."] },
        { id: "stream", label: "A stream resumes on B", text: ["A client was watching s1, and its connection now lands on B.", "B sends the stored Events after number 40 from the Record, then the ones that follow.", "No gap and no repeat. Partial text comes from the writer alone, and the stored reply holds the whole text."] },
      ],
      draw() {
        const route = (points, states, o = {}) => {
          const every = ["hit", "forward", "refuse", "stream"];
          return arrow(points, { hot: states, ghost: every.filter((s) => !states.split(" ").includes(s)).join(" "), ...o });
        };
        let out = "";
        out += route([[150, 200], [220, 200]], "hit forward refuse stream");
        out += route([[380, 180], [480, 104]], "forward refuse stream");
        out += route([[380, 220], [480, 296]], "hit");
        out += route([[670, 76], [780, 166]], "forward refuse stream");
        out += route([[670, 324], [780, 234]], "hit forward");
        out += route([[556, 128], [556, 272]], "forward");
        out += route([[596, 272], [596, 128]], "forward", { dash: true });
        out += route([[480, 56], [85, 56], [85, 156]], "forward refuse stream", { dash: true });
        out += route([[85, 244], [85, 344], [480, 344]], "refuse");

        const ghostIn = (states) => ({ ghost: states });
        out += box([20, 156, 130, 88], [["Client", "t"], ["any request for s1", "", { only: "all" }], ["steers s1", "", { only: "hit forward refuse" }], ["watches s1", "", { only: "stream" }]]);
        out += box([220, 156, 160, 88], [["Load balancer", "t"], ["hash of session-id"]]);
        out += box([480, 32, 190, 96], [["Instance B", "t"], ["not the writer of s1"]], ghostIn("hit"));
        out += box([480, 272, 190, 96], [["Instance A", "t"], ["the writer of s1"]], { hot: "all hit forward refuse", ghost: "stream" });
        out += box([780, 148, 160, 104], [["Store", "t"], ["Records and"], ["Liveness rows"]]);

        out += note(110, 46, "A's answer, relayed", { only: "forward" });
        out += note(110, 46, "409 not_writer, Gotato-Writer: address of A", { only: "refuse" });
        out += note(110, 46, "Events 41 to the head, then new ones", { only: "stream" });
        out += note(110, 46, "the answer", { only: "all" });
        out += note(110, 366, "the same request, sent to the address of A", { only: "refuse all" });
        out += line(546, 196, "the same request,", { anchor: "end", only: "forward all" });
        out += line(546, 214, "Gotato-Forwarded: true", { cls: "m", anchor: "end", only: "forward all" });
        out += note(742, 100, "Claim of A, A is alive", { only: "forward refuse" });
        out += note(742, 100, "Entries after 40", { only: "stream" });
        out += note(742, 100, "read s1", { only: "all" });
        out += note(742, 312, "write", { only: "all hit forward" });
        out += note(20, 268, "Last-Event-ID: 40", { cls: "m", only: "stream" });

        const steps = {
          hit: [[185, 200], [430, 258], [725, 279]],
          forward: [[185, 200], [430, 142], [725, 121], [556, 240], [596, 160], [280, 56]],
          refuse: [[185, 200], [430, 142], [725, 121], [410, 56], [280, 344]],
          stream: [[185, 200], [430, 142], [725, 121], [410, 56]],
        };
        for (const [path, spots] of Object.entries(steps)) spots.forEach(([x, y], i) => { out += step(x, y, i + 1, path); });
        return out;
      },
    },
  };

  for (const [id, diagram] of Object.entries(DIAGRAMS)) {
    const panel = $(`#panel-${id}`);
    const choices = diagram.cases.map((c) => `<label><input type="radio" name="${id}" value="${c.id}"><span>${esc(c.label)}</span></label>`);
    panel.innerHTML = `<fieldset class="pick"><legend>${diagram.pick}</legend>${choices.join("")}</fieldset>
      <div class="scroll" tabindex="0" role="region" aria-label="Diagram"><svg class="diagram" viewBox="0 0 960 ${diagram.height}" role="img" aria-label="${esc(diagram.label)}">${diagram.draw()}</svg></div>
      <dl class="readout" aria-live="polite"></dl>`;
    const marked = $$("[data-hot], [data-bad], [data-ghost], [data-only]", panel);
    const has = (node, kind, state) => {
      const list = node.getAttribute(`data-${kind}`);
      return list !== null && (list === "*" || list.split(" ").includes(state));
    };
    const show = (state) => {
      for (const node of marked) {
        for (const kind of ["hot", "bad", "ghost"]) node.classList.toggle(kind, has(node, kind, state));
        if (node.hasAttribute("data-only")) node.style.display = has(node, "only", state) ? "" : "none";
      }
      const { text: answers } = diagram.cases.find((c) => c.id === state);
      $(".readout", panel).innerHTML = diagram.terms.map((term, i) => `<div><dt>${term}</dt><dd>${esc(answers[i])}</dd></div>`).join("");
    };
    $(".pick", panel).addEventListener("change", (event) => show(event.target.value));
    $("input", panel).checked = true;
    show(diagram.cases[0].id);
  }
})();
