// What a person can work on the page: the theme, tabs and the copy buttons.
// It is a plain script that sets window.Gotato for diagrams.js, since a page
// opened from file:// cannot load modules.
window.Gotato = (() => {
  "use strict";

  const $ = (selector, root = document) => root.querySelector(selector);
  const $$ = (selector, root = document) => [...root.querySelectorAll(selector)];

  /* ---------- Theme ---------- */

  const theme = $("#theme");
  const root = document.documentElement;

  function setTheme(next) {
    root.dataset.theme = next;
    theme.setAttribute("aria-label", `Switch to the ${next === "dark" ? "light" : "dark"} theme`);
  }

  theme.addEventListener("click", () => {
    setTheme(root.dataset.theme === "dark" ? "light" : "dark");
    try {
      localStorage.setItem("gotato-theme", root.dataset.theme);
    } catch (error) {
      // Storage may be off: the choice then lasts as long as the page.
      if (!(error instanceof DOMException)) throw error;
    }
  });
  setTheme(root.dataset.theme);

  /* ---------- Tabs ---------- */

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
  for (const list of $$('[role="tablist"]')) tabs(list);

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
    setTimeout(() => { button.textContent = "Copy"; }, SAID_FOR_MS);
  });

  return { $, $$ };
})();
