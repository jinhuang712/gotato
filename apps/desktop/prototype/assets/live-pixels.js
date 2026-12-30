// Motion study in the 14 pt slot of the live line. The app paints its own frames in Go.
(() => {
  const { sin, cos, PI } = Math;
  const lerp = (a, b, t) => a + (b - a) * t;
  function smooth(x) {
    x = Math.min(1, Math.max(0, x));
    return x * x * (3 - 2 * x);
  }
  const ease = (t, a, b) => smooth((t - a) / (b - a));
  const pulse = (t, a, b, c, d) => ease(t, a, b) - ease(t, c, d);
  const base = [
    [3.75, 3.75],
    [10.25, 3.75],
    [3.75, 10.25],
    [10.25, 10.25],
  ];
  // Each square has a center, side length, opacity and share of blue.
  function pose() {
    return base.map(([x, y]) => [x, y, 4.5, 0.66, 0]);
  }
  function shift(p, i, x, y, u) {
    const q = p[i];
    q[0] = lerp(q[0], x, u);
    q[1] = lerp(q[1], y, u);
  }
  function size(p, w, u) {
    for (const s of p) s[2] = lerp(s[2], w, u);
  }
  function glow(p, i, value) {
    p[i][3] = lerp(0.66, 1, value);
    p[i][4] = value;
  }
  function read(t, p) {
    const u = pulse(t, 0.05, 0.25, 0.72, 0.94);
    size(p, 4, u);
    const down = ease(t, 0.32, 0.59);
    for (let i = 0; i < 4; i++) {
      const top = i < 2;
      p[i][1] += u * (top ? -1.64 : 1.64);
      p[i][0] += u * (top ? -1 : 1);
      const v = top ? 1 - down : down;
      p[i][3] = 0.66 + u * (v * 0.63 - 0.31);
      if (i % 2 === 0) p[i][4] = v * u;
    }
  }
  function edit(t, p) {
    const out = pulse(t, 0.04, 0.23, 0.68, 0.91);
    const angle = PI * ease(t, 0.23, 0.68);
    const x = 10.25 - 0.05 * out,
      r = 2.1 * out;
    const h = 3.25 + 0.55 * out;
    for (const i of [1, 3]) {
      const side = i === 1 ? 1 : -1;
      p[i][0] = x + side * sin(angle) * r;
      p[i][1] = 7 - side * cos(angle) * h;
      p[i][2] = 4.5 - 1.5 * out;
    }
    p[0][3] = p[2][3] = 0.66 - 0.27 * out;
    glow(p, 1, pulse(t, 0, 0.16, 0.75, 1));
    p[3][3] = 0.66 + out * 0.22;
  }
  function write(t, p) {
    const u = pulse(t, 0.05, 0.2, 0.8, 0.96);
    const sx = pulse(t, 0.08, 0.225, 0.79, 0.93);
    const sy = pulse(t, 0.19, 0.32, 0.7, 0.81);
    const order = [0, 2, 1, 3];
    size(p, 2.72, u);
    for (let i = 0; i < 4; i++) {
      const j = order[i];
      p[j][0] = lerp(p[j][0], 1.75 + 3.5 * i, sx);
      p[j][1] = lerp(p[j][1], 7, sy);
      const at = 0.3 + i * 0.11;
      const ink = pulse(t, at - 0.075, at, at + 0.045, at + 0.13);
      glow(p, j, ink);
      p[j][3] = lerp(0.66, 0.22 + 0.66 * ease(t, at - 0.08, at), u) + 0.11 * ink;
    }
  }
  function bash(t, p) {
    const u = pulse(t, 0.02, 0.22, 0.74, 0.95);
    const step = pulse(t, 0.23, 0.34, 0.46, 0.61) + 0.72 * pulse(t, 0.55, 0.66, 0.71, 0.82);
    size(p, 3.5, u);
    shift(p, 0, 4 + step, 2.25, u);
    shift(p, 2, 4 + step, 11.75, u);
    shift(p, 1, 8.15 + step, 7, u);
    shift(p, 3, 11.8, 11.75, u);
    for (const i of [0, 1, 2]) p[i][3] = 0.66 + 0.25 * u;
    glow(p, 3, u * (1 - 0.82 * pulse(t, 0.38, 0.46, 0.53, 0.62)));
  }
  function search(t, p) {
    const u = pulse(t, 0.02, 0.18, 0.81, 0.98);
    size(p, 2.85, u);
    const path = [
      [0, 0],
      [-3.5, -3.5],
      [0, -3.5],
      [3.5, -3.5],
      [3.5, 0],
      [0, 0],
      [-3.5, 0],
      [-3.5, 3.5],
      [0, 3.5],
      [3.5, 3.5],
      [0, 0],
    ];
    const phase = Math.max(0, Math.min(10, (t - 0.1) * 12));
    const k = Math.min(9, Math.floor(phase)),
      v = smooth(phase - k);
    const x = lerp(path[k][0], path[k + 1][0], v);
    const y = lerp(path[k][1], path[k + 1][1], v);
    for (let i = 0; i < 4; i++) {
      shift(p, i, 5.25 + (i % 2) * 3.5 + x, 5.25 + Math.floor(i / 2) * 3.5 + y, u);
    }
    glow(p, 3, u);
  }
  function fetchPage(t, p) {
    const u = pulse(t, 0.04, 0.21, 0.77, 0.96);
    size(p, 3.55, u);
    for (const i of [0, 1, 2, 3]) {
      const a = i < 2 ? 0.35 : 0.27,
        delay = a + (i % 2) * 0.1;
      const fall = ease(t, delay, delay + 0.21);
      const y = (i < 2 ? 2 : 6.5) + fall * 5.45;
      shift(p, i, i % 2 ? 10 : 4, y, u);
      glow(p, i, u * pulse(t, delay - 0.08, delay + 0.07, delay + 0.15, delay + 0.27));
    }
  }
  function view(t, p) {
    const u = pulse(t, 0.04, 0.29, 0.64, 0.94);
    size(p, 3.5, u);
    for (let i = 0; i < 4; i++) {
      shift(p, i, i % 2 ? 12 : 2, i < 2 ? 2 : 12, u);
      p[i][3] = 0.66 + 0.3 * pulse(t, 0.3, 0.42, 0.53, 0.7);
    }
    glow(p, 1, u);
  }
  function skill(t, p) {
    const ring = pulse(t, 0.03, 0.22, 0.24, 0.87);
    for (let i = 0; i < 4; i++) {
      const slot = [2, 3, 0, 1].indexOf(i);
      const a = 0.21 + 0.14 * slot;
      const out = pulse(t, 0.03, 0.21, a, a + 0.16);
      p[i][2] = 4.5 - 1.45 * out;
      shift(p, i, i % 2 ? 12.2 : 1.8, i < 2 ? 1.8 : 12.2, out);
      glow(p, i, pulse(t, a - 0.05, a + 0.09, a + 0.15, a + 0.28));
      p[i][3] -= 0.33 * ring * out;
    }
  }
  function remember(t, p) {
    const pop = pulse(t, 0.1, 0.32, 0.5, 0.72);
    p[1][2] -= 0.92 * pop;
    shift(p, 1, 12, 2, pop);
    glow(p, 1, pulse(t, 0.05, 0.28, 0.77, 0.96));
    for (const i of [0, 2, 3]) p[i][3] += 0.24 * pulse(t, 0.6, 0.71, 0.76, 0.94);
  }
  // The first two trials kept all cell positions fixed.
  function matrix(t, p) {
    const col = [0, 1, 2, 3, 3, 2, 1][Math.floor(t * 7)];
    p.length = 0;
    for (let row = 0; row < 3; row++)
      for (let i = 0; i < 4; i++) {
        if ((row === 1 && i > col) || (row === 2 && i === 3)) continue;
        p.push([1.75 + i * 3.5, 3.5 + row * 3.5, 2.7, [0.82, 1, 0.56][row], Number(row === 1 && i === col)]);
      }
  }
  function working(t, p) {
    for (const [i, j] of [0, 1, 3, 2].entries()) {
      const wave = Math.max(0, 1 - Math.abs(((t + 1.5 - i / 4) % 1) - 0.5) * 3);
      glow(p, j, wave);
      p[j][3] = 0.24 + 0.76 * wave;
    }
  }
  function thinking(t, p) {
    p.length = 0;
    for (let i = 0; i < 3; i++) {
      const wave = pulse((t + 1 - 0.09 * i) % 1, 0, 0.3, 0.3, 0.64);
      p.push([2 + i * 5, 7 - 1.4 * wave, 3, 0.31 + 0.69 * wave, Number(i === 1)]);
    }
  }
  const motions = {
    matrix: [matrix, 1600],
    working: [working, 1800],
    thinking: [thinking, 1900],
    read: [read, 2050],
    edit: [edit, 2200],
    write: [write, 2240],
    bash: [bash, 1950],
    search: [search, 2730],
    fetch: [fetchPage, 2050],
    view: [view, 2040],
    skill: [skill, 2310],
    remember: [remember, 1920],
  };
  const reduced = matchMedia("(prefers-reduced-motion: reduce)");
  const samples = document.querySelectorAll("[data-pixels]");
  let frame;
  function paint(ms) {
    cancelAnimationFrame(frame);
    for (const canvas of samples) {
      const [motion, period] = motions[canvas.dataset.pixels];
      const squares = pose();
      motion(reduced.matches ? 0.44 : (ms % period) / period, squares);
      const ctx = canvas.getContext("2d");
      ctx.setTransform(canvas.width / 14, 0, 0, canvas.height / 14, 0, 0);
      ctx.clearRect(0, 0, 14, 14);
      const ink = getComputedStyle(canvas).color;
      for (const [x, y, w, a, blue] of squares) {
        ctx.globalAlpha = a;
        ctx.fillStyle = blue ? `color-mix(in srgb, #00add8 ${blue * 100}%, ${ink})` : ink;
        ctx.beginPath();
        ctx.roundRect(x - w / 2, y - w / 2, w, w, w * 0.245);
        ctx.fill();
      }
    }
    if (!reduced.matches) frame = requestAnimationFrame(paint);
  }
  const choice = document.querySelector("#action");
  function update() {
    if (choice) {
      const mark = samples[0];
      mark.dataset.pixels = choice.value;
      const [recap, target = ""] = choice.selectedOptions[0].dataset.target.split(" · ");
      document.querySelector("#recap").textContent = recap;
      document.querySelector("#target").textContent = target;
      const waiting = choice.value === "working";
      let state = "running_tool";
      if (waiting) state = "waiting_model";
      if (choice.value === "thinking") state = "streaming_reply";
      for (const label of document.querySelectorAll(".chain .state"))
        label.classList.toggle("on", label.textContent === state);
      const call = document.querySelector("#call");
      if (waiting) document.querySelector("#total").append(mark);
      else if (choice.value === "thinking") call.append(mark);
      else call.prepend(mark);
      call.hidden = waiting;
    }
    paint(performance.now());
  }
  choice?.addEventListener("change", update);
  reduced.addEventListener("change", update);
  new MutationObserver(update).observe(document.documentElement, {
    attributes: true,
    attributeFilter: ["data-theme"],
  });
  update();
})();
