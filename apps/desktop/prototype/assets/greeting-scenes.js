// Small pictures on the grid of the logo, for the top of a new conversation.
// A scene is a few sprites and lines placed anew at each beat. Its columns count
// from the middle, so that the same scene fills a small field or a wide one.
// The app would paint its own frames in Go.

const SCENE_ROWS = 11;
const SCENE_HALF = 10;
const SCENE_BEAT_MS = 340;
const SCENE_GROUND = SCENE_ROWS - 1;
// How strong the ink of each mark of a sprite is. "b" is the one blue.
const SCENE_INK = { 1: 0.2, 2: 0.48, 3: 0.86, b: 1 };

// A field collects the cells of one beat. A later cell covers an earlier one,
// and "o" cuts a hole, as an eye does.
function sceneField(half) {
  const cells = new Map();
  const put = (x, y, mark) => {
    if (Math.abs(x) > half || y < 0 || y >= SCENE_ROWS || mark === ".") return;
    const key = `${x},${y}`;
    if (mark === "o") cells.delete(key);
    else cells.set(key, { x, y, ink: SCENE_INK[mark], blue: mark === "b" ? 1 : 0 });
  };
  const sprite = (x, y, rows) => {
    rows.forEach((row, dy) => [...row].forEach((mark, dx) => put(x + dx, y + dy, mark)));
  };
  // line gives every column of the field a mark, or none.
  const line = (y, markOf) => {
    for (let x = -half; x <= half; x++) put(x, y, markOf(x));
  };
  // hills fills each column from the height given up from the ground.
  const hills = (heightOf, mark) => {
    for (let x = -half; x <= half; x++) {
      for (let y = SCENE_ROWS - heightOf(x); y < SCENE_ROWS; y++) put(x, y, mark);
    }
  };
  return { cells, half, put, sprite, line, hills };
}

const mod = (a, n) => ((a % n) + n) % n;
const at = (list, t) => list[mod(Math.floor(t), list.length)];
// scatter is a fixed number from 0 to 1 for a whole number, for stars and snow.
const scatter = (n) => mod(Math.sin(n * 127.1) * 43758.5453, 1);
// along places something every so many columns over the whole width and a little past it.
const along = (f, step, offset, place) => {
  const last = Math.floor((f.half + step - offset) / step);
  for (let k = Math.ceil((-f.half - step - offset) / step); k <= last; k++) place(k * step + offset, k);
};
const swell = (x, t) => (mod(x + t, 7) < 3 ? "2" : "1");

const FISH = [
  ["3...33333..", "33.33333o3.", ".3333333333", "33.3333333.", "3...3333..."],
  ["....33333..", "33.33333o3.", "33333333333", "33.3333333.", "....3333..."],
];

function fish(f, t) {
  f.line(SCENE_GROUND, () => "1");
  for (const root of [-9, 8, -23, 21, -37, 34, 46, -49]) {
    for (let y = 6; y < SCENE_GROUND; y++) f.put(root + (mod(y + Math.floor(t / 2), 4) < 2 ? 0 : 1), y, "2");
  }
  f.sprite(-6 + at([0, 0, 1, 1, 1, 0, 0, -1, -1, -1], t / 3), 3, at(FISH, t / 2));
  for (const start of [0, 9]) {
    const age = mod(t + start, 18);
    if (age < 6) f.put(7 + (age % 2), 5 - age, "b");
  }
}

function mountain(f, t) {
  const rise = Math.min(3, Math.floor(mod(t, 60) / 5));
  f.sprite(6, 4 - rise, [".b.", "bbb", ".b."]);
  f.hills((x) => 7 - Math.min(5, Math.abs(mod(x + 13, 20) - 10)), "2");
  f.hills((x) => 9 - Math.abs(x + 3), "3");
  f.sprite(-5, 2, ["..1..", ".111.", "1o1o1"].map((r) => r.replaceAll("o", ".")));
  f.sprite(-f.half - 6 + mod(Math.floor(t / 2), 2 * f.half + 12), 3, ["..22.", "22222"]);
}

function beach(f, t) {
  const edge = 1 + at([0, 1, 2, 3, 3, 2, 1, 0], t);
  f.sprite(5, 0, [".2.", "222", ".2."]);
  f.line(7, (x) => (x > 3 && mod(x - Math.floor(t / 2), 9) < 3 ? "1" : "."));
  f.line(9, (x) => (x < edge ? "1" : "2"));
  f.sprite(edge, 9, ["bb"]);
  f.line(SCENE_GROUND, (x) => (x < edge + 1 ? "1" : "2"));
  f.sprite(-9, 2, ["...333...", ".3333333.", "323323323", "....2....", "....2....", "....2....", "....2...."]);
  f.sprite(-3, 8, ["333"]);
}

const HOUSE = ["....1....", "..11111..", "111111111", ".1111111.", ".1oo1oo1.", ".1oo1oo1.", ".1111111.", ".1111111."];

function rain(f, t) {
  along(f, 14, 0, (x, k) => Math.abs(x) > 10 && f.sprite(x - 4, 2 + mod(k, 2), HOUSE));
  for (let x = -f.half; x <= f.half; x += 3) {
    if (Math.abs(x) > 9) f.put(x, mod(t + Math.floor(scatter(x) * 19), SCENE_ROWS), "2");
  }
  f.line(SCENE_GROUND, (x) => (mod(x * 3 + t, 7) === 0 ? "2" : "1"));
  for (let i = 0; i < 6; i++) {
    const y = 5 + mod(t + i * 2, 6);
    if (y < SCENE_GROUND) f.put(-5 + i * 2, y, i % 3 === 1 ? "b" : "2");
  }
  f.sprite(-6 + at([0, 0, 0, 1, 1, 1], t / 4), 0, ["....333......", "..3333333.3..", ".33333333333.", "3333333333333", ".22222222222."]);
}

function night(f, t) {
  for (let x = -f.half; x <= f.half; x += 3) {
    const y = Math.floor(scatter(x) * 6);
    f.put(x, y, mod(Math.floor(t / 3) + x, 4) === 0 ? "3" : "1");
  }
  f.hills((x) => 3 + Math.round(1.4 * Math.sin(x * 0.42)), "2");
  f.hills((x) => 1 + Math.round(0.9 + Math.sin(x * 0.3 + 2)), "3");
  f.sprite(2, 0, ["ooooooo", "o.333oo", "o333ooo", "o33oooo", "o333ooo", "oo333oo"]);
  const flight = mod(t, 34);
  if (flight < 6) f.sprite(-9 + flight, flight, ["1.", ".b"]);
}

const ON_THE_TABLE = [
  ["..........", ".22222222.", "1111111111", ".2222222..", "1111111111"],
  ["..1.1.1...", ".1111111..", "..11111...", "..22222...", "...222...."],
  ["..........", "..........", "..222222..", ".22222222.", "1111111111"],
];

function coffee(f, t) {
  along(f, 17, 0, (x, k) => k && f.sprite(x - 5, 5, at(ON_THE_TABLE, k)));
  for (let i = 0; i < 3; i++) {
    for (let y = 0; y < 4; y++) f.put(-4 + i * 3 + (mod(y + i + Math.floor(t / 2), 4) < 2 ? 0 : 1), y, y < 2 ? "1" : "2");
  }
  f.line(SCENE_GROUND, () => "1");
  f.sprite(-6, 5, ["3333333333...", "3333333333333", "33333b3333..3", "3333333333333", ".33333333...."]);
}

const SPROUT = [["b"], ["b", "2"], ["b.b", ".2.", ".2."], ["bb.bb", ".b2b.", "..2..", "..2.."], [".bb.bb", "..b2b.", "..2...", "..2..."]];

function potato(f, t) {
  along(f, 8, 4, (x, k) => {
    if (Math.abs(x) < 10) return;
    f.sprite(x - 2, 9, ["11111"]);
    f.sprite(x - 1, 6, mod(k + Math.floor(t / 6), 3) ? ["2.2", "222", ".2."] : [".2.", "222", ".2."]);
  });
  const age = mod(t, 44);
  const stage = age < 16 ? Math.floor(age / 4) : 3 + (Math.floor(age / 3) % 2);
  const leaves = SPROUT[stage];
  f.sprite([0, 0, -1, -2, -2][stage], 4 - leaves.length, leaves);
  f.line(SCENE_GROUND, () => "1");
  f.sprite(-6, 4, ["...3333333...", ".33333333333.", "3333333333333", "3333333333333", "3333333333333", ".33333333333."]);
  const eye = age % 14 === 9 ? "2" : "o";
  f.put(-2, 6, eye);
  f.put(2, 6, eye);
  f.sprite(-1, 8, ["ooo"]);
}

const SPOUT = [[], ["..b.."], [".bbb.", "..b.."], ["b.b.b", ".bbb.", "..b.."], ["b...b", ".b.b.", "..b.."], ["b...b"], []];

function whale(f, t) {
  const bob = at([0, 0, 0, 1, 1, 1], t / 2);
  const spout = SPOUT[Math.min(SPOUT.length - 1, Math.floor(mod(t, 22) / 2))];
  f.sprite(-6, 3 + bob - spout.length, spout);
  f.sprite(-9, 3 + bob, ["..33333.......3.3", ".3333333333...333", "33o33333333333.3.", "3333333333333333.", ".33333333333333..", "..222222222222..."]);
  f.line(9, (x) => swell(x, t));
  f.line(SCENE_GROUND, () => "1");
}

const FLAMES = [
  ["...3...", "..33...", "..333..", ".33b33.", ".3bbb3.", "..bbb.."],
  ["....3..", "...33..", ".3333..", ".33b33.", "33bbb3.", "..bbb.."],
  ["..3....", "..33.3.", "..3333.", ".33b33.", ".3bbb33", "..bbb.."],
];
const PINE = ["..1..", ".111.", "..1..", ".111.", "11111", "..1.."];

function campfire(f, t) {
  for (let x = -10; Math.abs(x) <= f.half + 4; x -= 7) f.sprite(x, 4 + (mod(x, 2) ? 1 : 0), PINE);
  for (let x = 6; x <= f.half + 4; x += 7) f.sprite(x, 4 + (mod(x, 2) ? 1 : 0), PINE);
  f.line(SCENE_GROUND, () => "1");
  f.sprite(-3, 3, at(FLAMES, t));
  f.sprite(-4, 9, ["333333333"]);
  const spark = mod(t, 9);
  if (spark < 4) f.put(1 - (spark % 2) * 2, 3 - spark, "2");
}

const TOWER = ["..3..", ".333.", ".2b2.", "33333", ".333.", ".111.", ".333.", ".111.", ".333.", "33333"];

function lighthouse(f, t) {
  const turn = mod(t, 20);
  let side = 0;
  if (turn < 8) side = 1;
  else if (turn >= 10 && turn < 18) side = -1;
  if (side) {
    for (let d = 3; d <= Math.min(f.half, 15); d++) {
      const spread = Math.floor(d / 5);
      for (let y = 2 - spread; y <= 2 + spread; y++) f.put(side * d, y, d < 7 ? "2" : "1");
    }
  }
  f.sprite(-2, 0, TOWER);
  f.line(SCENE_GROUND, (x) => (Math.abs(x) < 5 ? "3" : swell(x, Math.floor(t / 2))));
}

function snow(f, t) {
  for (let x = -f.half; x <= f.half; x += 2) f.put(x, mod(Math.floor(t / 2) + Math.floor(scatter(x) * 23), 11), "2");
  f.sprite(3 + (mod(Math.floor(t / 3), 2) ? 1 : 0), 0, ["1", "1"]);
  f.sprite(-6, 2, ["......3..33..", ".....333.33..", "....3333333..", "...333333333.", "..33333333333", "...222222222.", "...2bb222332.", "...2bb222332."]);
  f.line(SCENE_GROUND, () => "1");
}

function balloon(f, t) {
  const lift = at([0, 0, 1, 1, 2, 2, 2, 1, 1, 0], t / 3);
  f.hills((x) => 2 + Math.round(1.2 * Math.sin(x * 0.35 + 1)), "1");
  for (const start of [0, 23, 46, 69, 92]) {
    f.sprite(f.half + 5 - mod(Math.floor(t / 2) + start, Math.max(35, 2 * f.half + 10)), 2 + (start % 3), ["..11.", "11111"]);
  }
  f.sprite(-3, lift, ["..333..", ".33233.", "3323233", "3323233", ".33233.", "..333..", "..2.2..", "...b..."]);
}

// Each scene, by name, with the beat it rests at when the system asks for less motion.
const SCENES = [
  { name: "Fish", draw: fish, still: 2 },
  { name: "Mountain", draw: mountain, still: 20 },
  { name: "Beach", draw: beach, still: 3 },
  { name: "Potato", draw: potato, still: 18 },
  { name: "Whale", draw: whale, still: 6 },
  { name: "Campfire", draw: campfire, still: 0 },
  { name: "Night", draw: night, still: 3 },
  { name: "Coffee", draw: coffee, still: 0 },
  { name: "Lighthouse", draw: lighthouse, still: 0 },
  { name: "Balloon", draw: balloon, still: 0 },
  { name: "Snow", draw: snow, still: 0 },
  { name: "Rain", draw: rain, still: 0 },
];

// How each option shows a scene: how many columns to each side, how strong an
// empty cell is, over how many columns the edges fade, and whether the scene
// lies on the composer, with the line over it.
const SCENE_LOOKS = {
  A: { half: SCENE_HALF, empty: 0, fade: 0 },
  B: { half: SCENE_HALF, empty: 0.055, fade: 0 },
  C: { half: 54, empty: 0, fade: 34, stands: true },
};

function sceneCells(scene, half, beat) {
  const f = sceneField(half);
  scene.draw(f, beat);
  return f.cells;
}

const ease01 = (x) => x * x * (3 - 2 * x);

// blend is the cells between two beats: each cell fades to what it is next.
function blend(was, now, u) {
  const out = [];
  for (const key of new Set([...was.keys(), ...now.keys()])) {
    const a = was.get(key), b = now.get(key), c = b || a;
    const ink = (a ? a.ink : 0) * (1 - u) + (b ? b.ink : 0) * u;
    const blue = (a || c).blue * (1 - u) + (b || c).blue * u;
    out.push({ x: c.x, y: c.y, ink, blue });
  }
  return out;
}

// paintScene draws a scene into a canvas of the look's shape, ms after it began.
function paintScene(canvas, scene, look, ms, still) {
  const { half, empty, fade } = SCENE_LOOKS[look];
  const g = canvas.getContext("2d");
  const pitch = canvas.width / (2 * half + 1), side = pitch * 0.86;
  const style = getComputedStyle(canvas);
  g.clearRect(0, 0, canvas.width, canvas.height);
  const cell = (x, y, ink, color) => {
    const near = fade ? Math.min(1, (half + 1 - Math.abs(x)) / fade) : 1;
    g.globalAlpha = ink * near;
    g.fillStyle = color;
    g.beginPath();
    g.roundRect((x + half) * pitch, y * pitch, side, side, side * 0.25);
    g.fill();
  };
  if (empty) {
    for (let y = 0; y < SCENE_ROWS; y++) for (let x = -half; x <= half; x++) cell(x, y, empty, style.color);
  }
  const beat = still ? scene.still : Math.floor(ms / SCENE_BEAT_MS);
  const u = still ? 1 : ease01(Math.min(1, (ms / SCENE_BEAT_MS - beat) / 0.6));
  for (const c of blend(sceneCells(scene, half, Math.max(0, beat - 1)), sceneCells(scene, half, beat), u)) {
    if (c.blue < 1) cell(c.x, c.y, c.ink * (1 - c.blue), style.color);
    if (c.blue > 0) cell(c.x, c.y, c.ink * c.blue, "#00add8");
  }
}

Object.assign(window, { SCENES, SCENE_LOOKS, SCENE_ROWS, paintScene });
