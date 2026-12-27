// What a person can work on the page: the theme, the language, the movement, the
// picture of the window, the tabs and the copy buttons. It is a plain script, since a page opened from file:// cannot
// load modules.
(() => {
  "use strict";

  const root = document.documentElement;
  const all = (selector, within = document) => [...within.querySelectorAll(selector)];
  const say = (chinese, english) => (root.dataset.l === "zh" ? chinese : english);

  // keep saves a choice for the next visit. Storage may be off: the choice then
  // lasts as long as the page.
  function keep(name, value) {
    try {
      localStorage.setItem(name, value);
    } catch (error) {
      if (!(error instanceof DOMException)) throw error;
    }
  }

  /* ---------- Theme and language ---------- */

  const theme = document.getElementById("theme");
  const motion = document.getElementById("motion");
  const moves = () => root.dataset.motion !== "off";
  const languages = all("[data-set]");

  // mark tells a reader of the controls what each one does or holds now.
  function mark() {
    const dark = root.dataset.theme === "dark";
    theme.setAttribute("aria-label", dark
      ? say("切换到浅色", "Switch to the light theme")
      : say("切换到深色", "Switch to the dark theme"));
    for (const button of languages) {
      button.setAttribute("aria-pressed", button.dataset.set === root.dataset.l);
    }
    motion.setAttribute("aria-label", moves()
      ? say("停止动画", "Stop the animations")
      : say("播放动画", "Play the animations"));
  }

  theme.addEventListener("click", () => {
    root.dataset.theme = root.dataset.theme === "dark" ? "light" : "dark";
    keep("gotato-theme", root.dataset.theme);
    mark();
  });
  for (const button of languages) {
    button.addEventListener("click", () => {
      root.dataset.l = button.dataset.set;
      root.lang = button.lang;
      keep("lang", root.dataset.l);
      mark();
    });
  }
  mark();

  /* ---------- Movement ---------- */

  const calm = matchMedia("(prefers-reduced-motion: reduce)");

  // count runs the number of an amount up while its cells fill.
  function count(amount) {
    const number = amount.querySelector("b");
    const whole = number.textContent;
    const last = parseFloat(whole.replaceAll(",", ""));
    const unit = whole.replace(/^[\d,.]+/, "");
    const takes = parseFloat(getComputedStyle(amount).getPropertyValue("--grow"));
    const begins = performance.now();
    const step = (now) => {
      const part = Math.max(0, Math.min(1, (now - begins) / takes));
      number.textContent = part < 1 && moves() ? `${Math.floor(last * part).toLocaleString("en")}${unit}` : whole;
      if (part < 1 && moves()) requestAnimationFrame(step);
    };
    requestAnimationFrame(step);
  }

  // Stack the three waves on phones so every call and return stays visible.
  const spawn = document.querySelector("#parallel svg");
  const wide = spawn.getAttribute("viewBox");
  const phone = matchMedia("(max-width: 799px)");
  function placeWaves() {
    spawn.classList.toggle("stacked", phone.matches);
    spawn.setAttribute("viewBox", phone.matches ? "0 0 282 768" : wide);
    for (const group of all("[data-stack]", spawn)) {
      if (phone.matches) group.setAttribute("transform", group.dataset.stack);
      else group.removeAttribute("transform");
    }
  }
  phone.addEventListener("change", placeWaves);
  placeWaves();

  // Load only the visible theme, and stop decoding while the reader is away.
  const movies = all(".window video");
  const replay = document.getElementById("replay");
  replay.addEventListener("click", () => {
    replay.classList.toggle("paused");
    playback();
  });
  function playback() {
    for (const video of movies) {
      if (video.classList.contains("away") || document.hidden || zoom.open || calm.matches || !moves() || replay.classList.contains("paused")) {
        video.pause();
        continue;
      }
      if (!video.src) video.src = video.dataset.src;
      video.play().catch((error) => {
        if (!(error instanceof DOMException)) throw error;
        // Low Power Mode can require a gesture even for a silent replay.
        if (error.name === "NotAllowedError") {
          replay.classList.add("paused");
          replay.hidden = false;
        }
      });
    }
  }
  for (const video of movies) {
    video.addEventListener("playing", () => {
      video.classList.add("playing");
      replay.hidden = false;
    });
    video.addEventListener("error", () => { video.classList.remove("playing"); });
  }
  calm.addEventListener("change", playback);
  document.addEventListener("visibilitychange", playback);

  // What moves does so only while it is seen. The amounts fill once, as a reader
  // first comes to them.
  const seen = new IntersectionObserver((entries) => {
    for (const { target, isIntersecting } of entries) {
      target.classList.toggle("away", !isIntersecting);
      if (isIntersecting && target.matches(".rows li")) {
        seen.unobserve(target);
        if (moves() && !calm.matches) all(".amount", target).forEach(count);
      }
    }
    if (entries.some(({ target }) => target.matches("video"))) playback();
  });
  for (const each of all(".moves, .rows li, .window video")) {
    each.classList.add("away");
    seen.observe(each);
  }

  motion.addEventListener("click", () => {
    root.dataset.motion = moves() ? "off" : "on";
    keep("gotato-motion", root.dataset.motion);
    playback();
    mark();
  });

  /* ---------- The window, close up ---------- */

  // A click on the picture opens it larger, with the clicked point in the middle.
  // Without this, or with a key held, the link opens the picture itself.
  const zoom = document.createElement("dialog");
  const large = document.createElement("canvas");
  const close = document.createElement("button");
  zoom.className = "zoom";
  close.type = "button";
  close.append(...[["zh", "关闭"], ["en", "Close"]].map(([language, word]) => {
    const said = document.createElement("span");
    said.className = language;
    said.textContent = word;
    return said;
  }));
  zoom.append(large, close);
  zoom.addEventListener("click", () => zoom.close());
  zoom.addEventListener("close", () => {
    large.width = 0;
    playback();
  });

  // Zoom plain clicks and keyboard activation. Keep the original link for
  // modified clicks, including the browser’s open-in-new-tab shortcut.
  function isModified(event) {
    return event.metaKey || event.ctrlKey || event.shiftKey || event.altKey;
  }
  function freezeFrame(link, picture) {
    const video = link.querySelector("video.playing");
    const frame = video && video.readyState >= HTMLMediaElement.HAVE_CURRENT_DATA ? video : picture;
    large.width = picture.naturalWidth;
    large.height = picture.naturalHeight;
    large.getContext("2d").drawImage(frame, 0, 0, large.width, large.height);
  }

  for (const link of all(".window a")) {
    link.addEventListener("click", (event) => {
      if (!zoom.showModal || isModified(event)) return;
      const picture = link.querySelector("img");
      if (!picture.naturalWidth) return;
      event.preventDefault();
      const room = picture.getBoundingClientRect();
      // A key press has no point, and starts where a window is read from.
      const across = event.detail ? (event.clientX - room.left) / room.width : 0;
      const down = event.detail ? (event.clientY - room.top) / room.height : 0;
      // Freeze the exact frame that was clicked, at its original resolution.
      freezeFrame(link, picture);
      zoom.setAttribute("aria-label", say("放大查看 Gotato 桌面", "Gotato Desktop close-up"));
      if (!zoom.isConnected) document.body.append(zoom);
      zoom.showModal();
      playback();
      zoom.scrollTo({
        left: across * large.offsetWidth - zoom.clientWidth / 2,
        top: down * large.offsetHeight - zoom.clientHeight / 2,
        behavior: "instant",
      });
    });
  }

  /* ---------- Tabs ---------- */

  function tabs(list) {
    const buttons = all('[role="tab"]', list);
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
  all('[role="tablist"]').forEach(tabs);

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

  const SAID_FOR_MS = 1600; // how long a button says what it did

  for (const button of all(".copy")) {
    const words = [...button.childNodes];
    const code = button.parentElement.querySelector("code");
    button.addEventListener("click", async () => {
      if (await copied(code.textContent)) {
        button.textContent = say("已复制", "Copied");
      } else {
        getSelection().selectAllChildren(code);
        button.textContent = say("已选中", "Selected");
      }
      setTimeout(() => button.replaceChildren(...words), SAID_FOR_MS);
    });
  }
})();
