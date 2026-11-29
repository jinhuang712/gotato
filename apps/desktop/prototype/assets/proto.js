// The prototype's own switches: theme and window size.
// A link can set them: ?theme=dark&size=1280x800, and ?scroll=up leaves the stream scrolled up.

const protoParams = new URLSearchParams(location.search);

// How close to its end, in pixels, the stream still counts as following it.
const PROTO_END_SLACK_PX = 24;
// The composer's height at 8 lines, in pixels; past it the text scrolls.
const PROTO_COMPOSER_MAX_PX = 184;

// A private window refuses storage with a DOMException; the theme then lasts for the page only.
function protoRead(key) {
  try {
    return localStorage.getItem(key);
  } catch (err) {
    if (!(err instanceof DOMException)) throw err;
    return null;
  }
}

function protoWrite(key, value) {
  try {
    localStorage.setItem(key, value);
  } catch (err) {
    if (!(err instanceof DOMException)) throw err;
  }
}

function protoPress(selector, attr, value) {
  for (const b of document.querySelectorAll(selector)) b.setAttribute("aria-pressed", String(b.dataset[attr] === value));
}

// The theme is System, Light or Dark; System follows the operating system.
function protoTheme() {
  const system = matchMedia("(prefers-color-scheme: dark)");
  let theme = protoParams.get("theme") || protoRead("proto-theme") || "system";
  const apply = () => {
    const dark = theme === "dark" || (theme === "system" && system.matches);
    document.documentElement.dataset.theme = dark ? "dark" : "light";
    protoPress("[data-theme-set]", "themeSet", theme);
  };
  apply();
  system.addEventListener("change", apply);
  document.addEventListener("click", (e) => {
    const t = e.target.closest("[data-theme-set]");
    if (!t) return;
    theme = t.dataset.themeSet;
    protoWrite("proto-theme", theme);
    apply();
  });
}

// The size switch sets the window's width and height, as the person would by dragging its corner.
function protoSize() {
  const first = document.querySelector("[data-size-set][data-default]");
  if (!first) return;
  const apply = (size) => {
    const [w, h] = size.split("x");
    document.documentElement.style.setProperty("--win-w", w + "px");
    document.documentElement.style.setProperty("--win-h", h + "px");
    protoPress("[data-size-set]", "sizeSet", size);
  };
  apply(protoParams.get("size") || first.dataset.sizeSet);
  document.addEventListener("click", (e) => {
    const t = e.target.closest("[data-size-set]");
    if (t) apply(t.dataset.sizeSet);
  });
}

// The stream follows its end, and "Jump to latest" shows only after the person scrolls up.
function protoStream() {
  const stream = document.querySelector(".stream");
  if (!stream) return;
  const jump = document.querySelector(".jump");
  const atEnd = () => stream.scrollHeight - stream.scrollTop - stream.clientHeight < PROTO_END_SLACK_PX;
  const toEnd = () => { stream.scrollTop = stream.scrollHeight; };
  if (protoParams.get("scroll") !== "up") toEnd();
  if (!jump) return;
  stream.addEventListener("scroll", () => { jump.hidden = atEnd(); });
  jump.addEventListener("click", toEnd);
  jump.hidden = atEnd();
}

// The composer grows from 1 line to 8, then scrolls. Send is off while it is empty.
function protoComposer(area) {
  const send = area.closest(".composer").querySelector(".send");
  const locked = send && send.hasAttribute("data-locked");
  const grow = () => {
    area.style.height = "auto";
    area.style.height = Math.min(area.scrollHeight, PROTO_COMPOSER_MAX_PX) + "px";
    if (send && !locked) send.disabled = area.value.trim() === "";
  };
  area.addEventListener("input", grow);
  grow();
}

protoTheme();
protoSize();
protoStream();
for (const area of document.querySelectorAll(".composer textarea")) protoComposer(area);
