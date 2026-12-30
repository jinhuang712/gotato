// More scenes for the top of a new conversation, on the field of greeting-scenes.js.
// Each has a figure in the middle, which a small field shows alone, and scenery
// that runs out to both sides. One thing in each is blue.

const DISTANT_SAIL = [".1.", "11.", "111"];

function sailboat(f, t) {
  const bob = at([0, 0, 0, 1, 1, 1], t / 2);
  along(f, 26, 17, (x) => f.sprite(x, 6, DISTANT_SAIL));
  f.sprite(-5, bob, ["....3......", "...23......", "..223.2....", ".2223.22...", "22223.222..", "....3......", "33333333333", ".333333333.", "..3333333.."]);
  f.sprite(0, bob, [at(["bb", "b."], t / 2)]);
  f.line(9, (x) => swell(x, t));
  f.line(SCENE_GROUND, () => "1");
}

function building(f, x, height, wall, t) {
  const top = SCENE_ROWS - height;
  for (let y = top; y < SCENE_ROWS; y++) f.sprite(x - 3, y, [wall.repeat(7)]);
  for (let y = top + 1; y < SCENE_GROUND; y += 2) {
    for (const dx of [-2, 0, 2]) f.put(x + dx, y, scatter(x + dx * 5 + y * 11 + Math.floor(t / 12)) < 0.6 ? "o" : "1");
  }
}

function city(f, t) {
  f.hills((x) => 3 + Math.floor(scatter(Math.floor(x / 5)) * 4), "1");
  along(f, 9, 0, (x, k) => building(f, x, k === 0 ? 10 : 4 + Math.floor(scatter(k + 3) * 4), k === 0 ? "3" : "2", t));
  f.put(0, 0, mod(t, 6) < 3 ? "b" : "1");
}

const CARRIAGE = ["222222222", "2oo2o2oo2", "222222222", "222222222", ".22...22."];

function train(f, t) {
  along(f, 18, -Math.floor(t / 2), (x) => f.sprite(x, 3, ["111", ".1.", ".1.", ".1.", ".1.", ".1.", ".1."]));
  for (let i = 0; i < 4; i++) f.sprite(6 - i * 4 - mod(t, 4), 2 - i, i < 2 ? ["22", "22"] : ["11", "11"]);
  for (const x of [-12, -23, -34]) {
    f.sprite(x, 5, CARRIAGE);
    f.put(x + 9, 8, "2");
    f.put(x + 10, 8, "2");
  }
  f.sprite(-1, 4, ["3333...33.", "3oo3...33.", "3oo3333333", "3333333333", "333333333b", at([".22.22.22.", "22.22.22.."], t)]);
  f.line(SCENE_GROUND, (x) => (mod(x + t, 4) === 0 ? "2" : "1"));
}

function windmill(f, t) {
  along(f, 32, 0, (x) => x && f.sprite(x - 2, 5, ["1...1", ".1.1.", "..1..", ".111.", ".111."]));
  along(f, 4, 2, (x, k) => {
    if (Math.abs(x) < 5) return;
    f.put(x + (mod(k + Math.floor(t / 4), 3) ? 0 : 1), 8, "2");
    f.put(x, 9, "1");
  });
  f.line(SCENE_GROUND, () => "1");
  f.sprite(-3, 4, ["..222..", "..222..", ".22222.", ".22222.", "222o222", "222o222"]);
  for (let arm = 0; arm < 4; arm++) {
    const angle = (t * Math.PI) / 12 + (arm * Math.PI) / 2;
    for (let d = 1; d <= 4; d++) f.put(Math.round(Math.cos(angle) * d), 4 + Math.round(Math.sin(angle) * d), "3");
  }
  f.put(0, 4, "b");
}

const TAIL = [["..3", "..3", ".33", "33."], [".3.", "..3", ".33", "33."], ["3..", ".3.", ".33", "33."]];

function cat(f, t) {
  along(f, 24, 20, (x) => f.sprite(x, 4, [".1.1.", "11111", ".222.", ".222."]));
  f.line(8, () => "2");
  f.line(9, (x) => (mod(x, 6) ? "1" : "."));
  f.line(SCENE_GROUND, (x) => (mod(x + 3, 6) ? "1" : "."));
  f.sprite(-3, 0, ["3...3...", "33333...", "33333...", "33333...", ".33333..", ".333333.", ".333333.", ".333333."]);
  const eye = mod(t, 17) === 9 ? "3" : "o";
  f.put(-2, 2, eye);
  f.put(0, 2, eye);
  f.sprite(4, 4, at(TAIL, at([0, 1, 2, 1], t / 2)));
  f.sprite(-9 + at([0, 1, 2, 2, 1, 0], t / 2), 2 + at([0, 1, 0, -1], t / 3), at([["b.b", ".b."], [".b.", ".b."]], t));
}

const DUCKLING = ["...22", "2..2o", "22222", ".222."];

function ducks(f, t) {
  along(f, 6, 3, (x, k) => {
    if (Math.abs(x) < 28) return;
    for (let y = 3 + mod(k, 3); y < 9; y++) f.put(x + (y < 6 && mod(Math.floor(t / 4) + k, 2) ? 1 : 0), y, "1");
  });
  [-10, -17, -24].forEach((x, i) => f.sprite(x, 5 + mod(Math.floor(t / 2) + i, 2), DUCKLING));
  f.sprite(-2, 2 + at([0, 0, 1, 1], t / 2), ["......333.", "......3o3b", "......333.", "3....333..", "333333333.", ".33333333.", "..333333.."]);
  f.line(9, (x) => swell(x, Math.floor(t / 2)));
  f.line(SCENE_GROUND, () => "1");
}

function rocket(f, t) {
  for (let x = -f.half; x <= f.half; x += 5) f.put(x, Math.floor(scatter(x + 7) * 7), mod(x + Math.floor(t / 4), 3) ? "1" : "2");
  f.sprite(26, 1, ["..222..", ".22222.", "1111111", ".22222.", "..222.."]);
  f.sprite(-31, 2, [".11.", "1111", "1111", ".11."]);
  const lift = Math.max(0, Math.min(3, Math.round(4 * Math.sin(t / 8))));
  f.sprite(-2, 3 - lift, ["..3..", ".333.", ".3o3.", ".333.", ".333.", "33333", "3.3.3"]);
  if (lift) f.sprite(-2, 10 - lift, at([[".bbb.", "..b.."], [".b.b.", ".bbb."]], t));
  if (lift === 1) f.sprite(-7, 9, ["1.11.......11.1"]);
  f.line(SCENE_GROUND, (x) => (mod(x, 13) < 4 ? "2" : "1"));
}

const WEED = [["2.2", ".2.", "2.2"], [".2.", "222", ".2."]];

function desert(f, t) {
  f.hills((x) => 2 + Math.round(1.3 * Math.sin(x * 0.17 + 1)), "1");
  along(f, 21, 0, (x, k) => k && f.sprite(x, 5 + mod(k, 2), ["..2..", "2.2..", "222.2", "..222", "..2.."]));
  f.sprite(-4, 1, ["...333...", "...333..3", "3..333..3", "3..333..3", "3..333333", "3333333..", "...333...", "...333...", "...333..."]);
  if (mod(t, 40) > 8) f.sprite(-1, 0, [mod(t, 40) > 12 ? "bbb" : ".b."]);
  const roll = mod(Math.floor(t / 2), 2 * f.half + 8) - f.half - 4;
  f.sprite(roll, 7 - at([0, 1, 1, 0], roll), at(WEED, t / 2));
}

function penguin(f, t) {
  along(f, 25, 12, (x) => f.sprite(x, 4, ["...1.....", "..111....", ".1111.1..", "11111111.", "111111111", "111111111"]));
  f.line(SCENE_GROUND, () => "1");
  for (const x of [-15, 14]) f.sprite(x + at([0, 0, 1, 1], t / 2 + x), 5, [".33.", "3333", "3113", "3113", ".33."]);
  const step = Math.floor(t / 2) % 2;
  f.sprite(-4 + step, 0, ["..333..", ".33333.", ".3o3o3.", ".33b33.", "3331333", "3311133", "3311133", "3311133", ".33333."]);
  f.sprite(-4 + step, 9, [step ? ".22...." : "....22."]);
}

function turtle(f, t) {
  const gone = Math.floor(t / 3);
  along(f, 9, -gone, (x) => f.sprite(x, 8, ["1.1", ".1."]));
  f.line(SCENE_GROUND, () => "1");
  f.sprite(-8, 4, ["....3333.......", "..33233233..222", ".3323333233.2o2", ".33333333332222", "3333333333332..", at(["..22....22.....", "...22..22......"], gone)]);
  along(f, 47, 13 - gone, (x) => f.sprite(x, 7, ["b.b", ".b.", ".2."]));
}

function mushroom(f, t) {
  along(f, 11, 6, (x, k) => {
    if (Math.abs(x) > 11) f.sprite(x, 6 + mod(k, 2), [".222.", "22222", "..1..", "..1.."]);
  });
  f.line(SCENE_GROUND, () => "1");
  f.sprite(-6, 1, ["....33333....", "..333o33333..", ".3o33333o333.", "3333o33333o33", "2222222222222", "....11111....", "....11111....", "....11111....", "....11111...."]);
  f.sprite(at([5, 5, 6, 6, 7, 7, 7, 6, 6], t / 5), 7, ["..33.", "2.333", "22222"]);
  f.put(at([-9, -8, -8, -7, -8, -9, -10, -10], t / 2), at([6, 5, 4, 4, 3, 4, 5, 6], t / 2), "b");
}

function ufo(f, t) {
  along(f, 9, 4, (x, k) => Math.abs(x + 2) > 11 && f.sprite(x, 4 + mod(k, 2), PINE));
  f.line(SCENE_GROUND, () => "1");
  const age = mod(t, 32);
  if (age < 22) {
    for (let y = 5; y < SCENE_GROUND; y++) for (let x = 2 - y; x <= y - 2; x++) f.put(x, y, "1");
  }
  const lifted = Math.max(5, 7 - Math.floor(Math.max(0, age - 8) / 5));
  f.sprite(-2, age < 22 ? lifted : 7, [".333.", "33333", ".333."]);
  f.sprite(-5, 0, ["....333....", "...33333...", ".333333333.", "33333333333", "..2222222.."]);
  f.put(-4 + 2 * mod(t, 5), 3, "b");
}

const SPAN = 36;

function bridge(f, t) {
  const near = (x) => Math.abs(mod(x + SPAN / 2, SPAN) - SPAN / 2);
  const cable = (x) => 1 + Math.round(6 * (1 - (1 - near(x) / (SPAN / 2)) ** 2));
  for (let x = -f.half; x <= f.half; x++) {
    if (mod(x, 3) === 0) for (let y = cable(x); y < 8; y++) f.put(x, y, "1");
    f.put(x, cable(x), "2");
  }
  along(f, 23, Math.floor(t / 2), (x, k) => f.sprite(x, 6, mod(k, 2) ? [".22.", "2222"] : [".bb.", "bbbb"]));
  f.line(8, () => "3");
  along(f, SPAN, 0, (x) => f.sprite(x - 1, 0, ["3.3", "333", "3.3", "3.3", "333", "3.3", "3.3", "3.3", "333", "333"]));
  f.line(SCENE_GROUND, (x) => swell(x, Math.floor(t / 2)));
}

function jellyfish(f, t) {
  const drift = at([0, 0, 1, 1, 2, 2, 1, 1], t / 2);
  along(f, 9, 5, (x, k) => f.sprite(x, 7 + mod(k, 2), ["1.1", "111", ".1."]));
  along(f, 19, 0, (x, k) => k && f.sprite(x, 1 + mod(k + Math.floor(t / 4), 3), [".22.", "2222", "1.1.", ".1.1"]));
  f.line(SCENE_GROUND, () => "1");
  for (let i = 0; i < 5; i++) {
    for (let y = 4; y < 8; y++) f.put(-4 + i * 2 + (mod(y + i + Math.floor(t / 2), 4) < 2 ? 0 : 1), y + drift, "2");
  }
  f.sprite(-5, drift, at([["...33333...", ".333333333.", "33333333333", "33333333333"], ["...........", "..3333333..", ".333333333.", "33333333333"]], t / 4));
  const age = mod(t, 16);
  if (age < 9) f.put(8 + (age % 2), 8 - age, "b");
}

function tree(f, t) {
  f.line(8, (x) => (Math.abs(x) > 11 ? "1" : "."));
  along(f, 5, 0, (x) => Math.abs(x) > 11 && f.sprite(x, 7, ["2", "2", "2"]));
  f.line(SCENE_GROUND, () => "1");
  f.sprite(-2, 7, [".222.", ".222.", "22222"]);
  const lean = at([0, 0, 0, 1, 1, 1], t / 3);
  f.sprite(-4 + lean, 0, ["..33333..", ".3333333."]);
  f.sprite(-6, 2, [".33333333333.", "3333333333333", "3333333333333", ".33333333333.", "...3333333..."]);
  [[-6, 0, "2"], [5, 7, "b"], [8, 13, "2"]].forEach(([x, start, mark]) => {
    const age = mod(t + start, 20);
    if (age < 10) f.put(x + at([0, 1, 1, 0], age), 5 + Math.floor(age / 2), mark);
  });
}

function castle(f, t) {
  f.hills((x) => 5 + Math.round(1.5 * Math.sin(x * 0.16)), "1");
  f.line(7, (x) => (mod(x, 2) ? "." : "2"));
  for (const y of [8, 9]) f.line(y, () => "2");
  along(f, 20, 0, (x, k) => k && f.sprite(x - 2, 4, ["2.2.2", "22222", "22o22", "22222", "22222", "22222"]));
  f.line(SCENE_GROUND, () => "1");
  f.sprite(-7, 0, ["...............", ".......2.......", ".....3.3.3.....", "3.3..33333..3.3", "333..33o33..333", "3o3..33333..3o3", "333333333333333", "333333ooo333333", "333333ooo333333", "333333ooo333333"]);
  f.sprite(1, 0, at([["bb.", ".bb"], [".bb", "bb."]], t / 2));
  f.put(0, 0, "2");
}

// burst is one firework: it climbs, opens in a ring and goes out.
function burst(f, x, y, age, mark) {
  if (age < 4) f.put(x, 9 - age, "2");
  const reach = age - 3;
  if (reach < 1 || reach > 5) return;
  for (let ray = 0; ray < 8; ray++) {
    const angle = (ray * Math.PI) / 4;
    for (const d of [reach, reach - 1]) {
      const ring = reach > 4 ? "1" : mark;
      f.put(x + Math.round(Math.cos(angle) * d), y + Math.round(Math.sin(angle) * d), d === reach ? ring : "2");
    }
  }
}

function fireworks(f, t) {
  [[-40, 9, "2"], [-21, 4, "3"], [0, 0, "b"], [19, 12, "3"], [38, 6, "2"]].forEach(([x, start, mark]) => burst(f, x, 4, mod(t + start, 16), mark));
  f.hills((x) => 1 + Math.floor(scatter(Math.floor(x / 3)) * 3), "2");
}

const BIRD_RIGHT = ["..33.", "..3o2", "3333.", ".33.."];
const BIRD_LEFT = [".33..", "2o3..", ".3333", "..33."];
const tinted = (rows, mark) => rows.map((row) => row.replaceAll("3", mark));

function birds(f, t) {
  const wire = (x) => (Math.abs(mod(x, SPAN) - SPAN / 2) < 9 ? 5 : 6);
  f.hills((x) => 1 + Math.round(0.8 + 0.8 * Math.sin(x * 0.2)), "1");
  along(f, SPAN, SPAN / 2, (x) => f.sprite(x - 1, 4, ["222", ".2.", ".2.", ".2.", ".2.", ".2.", ".2."]));
  for (let x = -f.half; x <= f.half; x++) f.put(x, wire(x), "1");
  const hop = mod(t, 26) < 3 ? 1 : 0;
  const turned = mod(Math.floor(t / 9), 2) === 1;
  f.sprite(-9, 2, BIRD_RIGHT);
  f.sprite(-2, 2 - hop, tinted(turned ? BIRD_LEFT : BIRD_RIGHT, "b"));
  f.sprite(5, 2, turned ? BIRD_RIGHT : BIRD_LEFT);
  for (const x of [-38, -31, 30, 41]) f.sprite(x, 2, tinted(mod(x, 2) ? BIRD_LEFT : BIRD_RIGHT, "2"));
}

SCENES.push(
  { name: "Sailboat", draw: sailboat, still: 0 },
  { name: "City", draw: city, still: 0 },
  { name: "Train", draw: train, still: 1 },
  { name: "Windmill", draw: windmill, still: 2 },
  { name: "Cat", draw: cat, still: 0 },
  { name: "Ducks", draw: ducks, still: 0 },
  { name: "Rocket", draw: rocket, still: 12 },
  { name: "Desert", draw: desert, still: 20 },
  { name: "Penguin", draw: penguin, still: 0 },
  { name: "Turtle", draw: turtle, still: 9 },
  { name: "Mushroom", draw: mushroom, still: 4 },
  { name: "UFO", draw: ufo, still: 14 },
  { name: "Bridge", draw: bridge, still: 8 },
  { name: "Jellyfish", draw: jellyfish, still: 4 },
  { name: "Tree", draw: tree, still: 16 },
  { name: "Castle", draw: castle, still: 0 },
  { name: "Fireworks", draw: fireworks, still: 6 },
  { name: "Birds", draw: birds, still: 4 },
);
