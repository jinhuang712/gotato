// What the scripts of the page share: finding elements, writing values, tabs,
// pickers, bar charts and tables. It is a plain script that sets
// window.Gotato, since a page opened from file:// cannot load modules.
window.Gotato = (() => {
  "use strict";

  const $ = (selector, root = document) => root.querySelector(selector);
  const $$ = (selector, root = document) => [...root.querySelectorAll(selector)];

  /* ---------- Writing values ---------- */

  const ENTITIES = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" };
  const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ENTITIES[c]);
  const fixed = (n, digits) => n.toLocaleString("en-US", { minimumFractionDigits: digits, maximumFractionDigits: digits });
  const mb = (n) => `${fixed(n, 1)} MB`;
  const sec = (n) => `${fixed(n, 2)} s`;
  const pct = (n) => `${fixed(n, 2)}%`;
  const int = (n) => fixed(n, 0);
  const times = (a, b) => `${fixed(a / b, 1)}×`;

  // byId finds a harness in a group of the dataset.
  const byId = (group, id) => window.GOTATO_BENCHMARKS[group].items.find((item) => item.id === id);

  /* ---------- Tabs and pickers ---------- */

  function tabs(list) {
    const buttons = $$('[role="tab"]', list);
    const show = (button) => {
      for (const other of buttons) {
        const on = other === button;
        other.setAttribute("aria-selected", on);
        other.tabIndex = on ? 0 : -1;
        document.getElementById(other.getAttribute("aria-controls")).hidden = !on;
      }
    };
    // A link that names a tab opens it, and a picked tab can be linked to.
    const linked = () => buttons.find((button) => `#${button.id}` === location.hash);
    const pick = (button) => {
      show(button);
      history.replaceState(null, "", `#${button.id}`);
    };
    addEventListener("hashchange", () => linked() && show(linked()));
    list.addEventListener("click", (event) => {
      const button = event.target.closest('[role="tab"]');
      if (button) pick(button);
    });
    list.addEventListener("keydown", (event) => {
      const at = buttons.indexOf(document.activeElement);
      const to = { ArrowRight: at + 1, ArrowLeft: at - 1, Home: 0, End: buttons.length - 1 }[event.key];
      if (at < 0 || to === undefined) return;
      event.preventDefault();
      const button = buttons[(to + buttons.length) % buttons.length];
      button.focus();
      button.scrollIntoView({ block: "nearest", inline: "nearest" });
      pick(button);
    });
    show(linked() || buttons[0]);
  }

  // picker fills host with one button per choice and calls onPick with its id
  // and whether a person picked it.
  function picker(host, label, choices, onPick) {
    host.className = "pick";
    host.setAttribute("role", "group");
    host.setAttribute("aria-label", label);
    host.innerHTML = choices.map((c) => `<button type="button" data-id="${c.id}">${esc(c.label)}</button>`).join("");
    const pick = (id, byPerson) => {
      for (const button of $$("button", host)) button.setAttribute("aria-pressed", button.dataset.id === id);
      onPick(id, byPerson);
    };
    host.addEventListener("click", (event) => {
      const button = event.target.closest("button");
      if (button) pick(button.dataset.id, true);
    });
    pick(choices[0].id, false);
  }

  /* ---------- Bar chart ---------- */

  const NARROW = 620; // px, under which a bar goes below its name
  const PAD = 12; // px, from the edge of a chart to its text
  const NAMES = 218; // px, the least room for the names beside the bars
  const THICK = 20; // px, the height of a bar
  const HEAD = 38; // px, the line above a group of rows

  const text = (x, y, content, cls = "", anchor = "start") => `<text x="${x}" y="${y}" class="${cls}" text-anchor="${anchor}">${esc(content)}</text>`;
  const fillOf = (row, part) => `${row.own ? "own" : "other"}${part ? "-part" : ""}`;

  // widest measures the longest second line, which the bars must clear.
  const pen = document.createElement("canvas").getContext("2d");
  const widest = (rows) => {
    pen.font = `13px ${getComputedStyle(document.body).fontFamily}`;
    return Math.ceil(Math.max(...rows.map((row) => pen.measureText(row.sub || "").width)));
  };

  // rightOf is the room kept right of the bars, for the value and the ratio.
  function rightOf(narrow, ratios) {
    if (narrow) return PAD;
    return ratios ? 176 : 112;
  }

  // viewOf works out what all rows of a chart share.
  function viewOf(host, rows, width) {
    const narrow = width < NARROW;
    const ratios = rows.some((row) => row.ratio);
    const left = narrow ? PAD : Math.max(NAMES, widest(rows) + 30);
    const room = width - left - rightOf(narrow, ratios);
    const most = Math.max(...rows.flatMap((row) => [row.value, ...(row.runs || [])])) || 1;
    return {
      id: host.dataset.chart,
      width,
      narrow,
      left,
      valueX: width - (ratios && !narrow ? 76 : PAD),
      alone: rows.every((row) => row.own),
      scale: (value) => (value / most) * room,
    };
  }

  // shapeOf is the height of a row and how far down its bar begins. A narrow
  // row stacks its name, its second line, its bar and its legend.
  function shapeOf(row, narrow) {
    if (!narrow) return { height: row.parts ? 72 : 56, bar: 17 };
    const legend = row.parts ? 22 : 0;
    return row.sub ? { height: 74 + legend, bar: 46 } : { height: 58 + legend, bar: 30 };
  }

  function groundOf(row, at, view) {
    if (!row.own || view.alone) return "";
    return `<rect class="ground" x="0" y="${at.y}" width="${view.width}" height="${at.height - 4}" rx="8"/>`;
  }

  function nameOf(row, at, view) {
    const nameY = view.narrow || row.sub ? at.y + 22 : at.bar + 15;
    const name = text(PAD, nameY, row.name, "name");
    return row.sub ? name + text(PAD, at.y + 39, row.sub) : name;
  }

  function barOf(row, at, view) {
    const total = Math.max(view.scale(row.value), 2);
    if (row.open) return `<rect class="open" x="${view.left + 0.75}" y="${at.bar + 0.75}" width="${total - 1.5}" height="${THICK - 1.5}" rx="${Math.min(5, total / 2)}"/>`;
    const widths = row.parts ? row.parts.map((part) => view.scale(part.mb)) : [total];
    let x = view.left;
    const pieces = widths.map((width, i) => {
      const piece = `<rect class="${fillOf(row, i)}" x="${x}" y="${at.bar}" width="${width}" height="${THICK}"/>`;
      x += width;
      return piece;
    });
    const clip = `clip-${view.id}-${at.y}`;
    return `<clipPath id="${clip}"><rect x="${view.left}" y="${at.bar}" width="${total}" height="${THICK}" rx="${Math.min(5, total / 2)}"/></clipPath><g clip-path="url(#${clip})"><g class="bar">${pieces.join("")}</g></g>`;
  }

  function legendOf(row, at, view) {
    let x = view.left;
    const entries = (row.parts || []).map((part, i) => {
      const label = `${part.label} ${fixed(part.mb, 0)} MB`;
      const entry = `<rect class="${fillOf(row, i)}" x="${x}" y="${at.bar + 28}" width="9" height="9" rx="2.25"/>${text(x + 15, at.bar + 37, label)}`;
      x += label.length * 7 + 32;
      return entry;
    });
    return entries.join("");
  }

  const runsOf = (row, at, view) => (row.runs || []).map((run) => `<circle class="run" cx="${view.left + view.scale(run)}" cy="${at.bar + 10}" r="3.5"/>`).join("");

  function valueOf(row, at, view) {
    const x = view.valueX;
    const y = view.narrow ? at.y + 22 : at.bar + 15;
    const ground = row.warn ? `<rect x="${x - 66}" y="${y - 16}" width="72" height="23" rx="8" fill="var(--warn-soft)"/>` : "";
    const value = `<text x="${x}" y="${y}" class="value" text-anchor="end"${row.warn ? ' style="fill:var(--warn)"' : ""}>${esc(row.label)}</text>`;
    const ratio = row.ratio ? text(view.width - PAD, view.narrow ? at.y + 39 : y, row.ratio, "", "end") : "";
    return ground + value + ratio;
  }

  // barChart draws rows at the real width of host, so its text is never scaled.
  // A row is {name, value, label} and, when it has them, {sub, own, ratio,
  // warn, parts, runs, group, open}. A new group has a line above it, and an
  // open bar is an outline: its reading is not held against the others.
  function barChart(host, rows, title, grow) {
    const width = Math.floor(host.clientWidth);
    if (!width) return;
    const view = viewOf(host, rows, width);
    let y = 0;
    let group;
    const headOf = (row) => {
      if (row.group === group) return "";
      group = row.group;
      y += HEAD;
      return text(PAD, y - 13, group, "group");
    };
    const body = rows.map((row) => {
      const head = headOf(row);
      const shape = shapeOf(row, view.narrow);
      const at = { y, bar: y + shape.bar, height: shape.height };
      y += shape.height;
      return `<g>${head}${[groundOf, nameOf, barOf, legendOf, runsOf, valueOf].map((draw) => draw(row, at, view)).join("")}</g>`;
    }).join("");
    const spoken = `${title}. ${rows.map((row) => `${row.name}: ${row.label}`).join("; ")}`;
    host.innerHTML = `<svg class="chart${grow ? " grow" : ""}" role="img" aria-label="${esc(spoken)}" width="${width}" height="${y}" viewBox="0 0 ${width} ${y}">${body}</svg>`;
  }

  // Charts redraw when their width changes, a hidden one when it is shown.
  const redraw = new Map();
  const watcher = new ResizeObserver((entries) => {
    for (const { target } of entries) {
      if (target.clientWidth && target.clientWidth !== Number(target.dataset.width)) {
        target.dataset.width = target.clientWidth;
        redraw.get(target)?.();
      }
    }
  });
  let chartCount = 0;
  function chart(host, draw) {
    host.dataset.chart ||= String(++chartCount);
    redraw.set(host, () => draw(false));
    watcher.observe(host);
  }

  /* ---------- Tables ---------- */

  function cell(column, item, lowest) {
    const value = column.get(item);
    const cls = [column.text && "text", column.best && value === lowest && "best"].filter(Boolean).join(" ");
    return `<td${cls ? ` class="${cls}"` : ""}>${column.show ? column.show(value, item) : esc(value)}</td>`;
  }

  // A column is {label, get, show, best, text}; best marks the lowest value in
  // bold, and text sets the column to the left.
  function table(label, items, columns) {
    const lowest = columns.map((c) => (c.best ? Math.min(...items.map(c.get)) : null));
    const head = columns.map((c) => `<th scope="col"${c.text ? ' class="text"' : ""}>${c.label}</th>`).join("");
    const body = items.map((item) => {
      const cells = columns.map((c, i) => cell(c, item, lowest[i])).join("");
      return `<tr${item.id === "gotato" ? ' class="own"' : ""}><th scope="row">${esc(item.name)}<small>${esc(item.version)}</small></th>${cells}</tr>`;
    }).join("");
    return `<div class="table-scroll" tabindex="0" role="region" aria-label="${esc(label)}"><table><thead><tr><th scope="col">Harness</th>${head}</tr></thead><tbody>${body}</tbody></table></div>`;
  }

  // place is where an item's reading stands among others, 1 being the lowest.
  // Equal readings share a place.
  const place = (items, key, item) => 1 + items.filter((other) => other[key] < item[key]).length;

  return { $, $$, esc, fixed, mb, sec, pct, int, times, tabs, picker, barChart, chart, table, byId, place };
})();
