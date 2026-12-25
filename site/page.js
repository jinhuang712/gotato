// What a person can work on the page: the theme, the language, the tabs and the
// copy buttons. It is a plain script, since a page opened from file:// cannot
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
