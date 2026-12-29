// Run with Playwright and Chrome available: node --test scripts/site.test.js
const { test } = require("node:test");
const { resolve } = require("node:path");
const { pathToFileURL } = require("node:url");
const assert = require("node:assert/strict");
const { chromium } = require("playwright");

const site = pathToFileURL(resolve(__dirname, "../site/index.html")).href;

test("the site restores one language and keeps controls and readings in view", async t => {
  const browser = await chromium.launch({ channel: "chrome" });
  t.after(() => browser.close());
  const page = await browser.newPage();
  await page.goto(site);
  await page.emulateMedia({ reducedMotion: "reduce", colorScheme: "dark" });
  await checkLocale("en-US");
  await checkLocale("zh-CN");
  await page.evaluate(() => document.fonts.ready);
  await checkCards(1200);
  await checkCards(850);
  await checkCards(700);
  await checkCards(620);
  await checkCards(390);
  await checkCards(320);

  async function checkLocale(locale) {
    await page.evaluate(value => {
      localStorage.setItem("lang", value);
      localStorage.setItem("gotato-theme", "system");
    }, locale);
    await page.reload();
    const lang = locale.slice(0, 2);
    const current = page.locator(`[data-theme=dark] [data-set=${lang}][aria-pressed=true]`);
    if (!await current.isVisible() || await page.locator(".lead > span:visible").count() !== 1) {
      throw Error(`Unexpected theme or language for ${locale}`);
    }
  }

  async function checkCards(viewportWidth) {
    await page.setViewportSize({ width: viewportWidth, height: 800 });
    await page.evaluate(() => {
      const tabs = [...document.querySelectorAll("#cards [role=tab]")];
      if (tabs.length !== 10) throw Error(`Expected 10 cards, found ${tabs.length}`);
      if (document.querySelector("#cards :is(.layout-controls, .finish, .words, [aria-pressed])")) throw Error("A card has controls");
      for (const language of document.querySelectorAll("[data-set]")) {
        language.click();
        checkLayout();
        for (const tab of tabs) {
          tab.click();
          checkScene(tab);
        }
      }

      function checkLayout() {
        const visible = [".top nav", ".actions", "#how .scroll", "#cards .tabs", "#start .tabs"];
        for (const selector of visible) {
          const row = document.querySelector(selector);
          if (row.scrollWidth > row.clientWidth + 1) throw Error(selector + " overflows at " + innerWidth);
        }
        for (const selector of [".top nav", ".actions", "#start .tabs"]) {
          const row = document.querySelector(selector);
          if (row.firstElementChild.offsetTop !== row.lastElementChild.offsetTop) {
            throw Error(selector + " wraps at " + innerWidth);
          }
        }
        if (document.documentElement.scrollWidth > innerWidth) throw Error("The page overflows at " + innerWidth);
        const list = tabs[0].parentElement.getBoundingClientRect();
        for (const tab of tabs) {
          const { left, right, width } = tab.getBoundingClientRect();
          if (!width || left < list.left - 1 || right > list.right + 1 || tab.scrollWidth > tab.clientWidth) {
            throw Error(`${tab.id} is clipped at ${innerWidth}`);
          }
        }
        if (tabs.at(-1).offsetTop !== tabs.at(-2).offsetTop) throw Error("The last tab is alone at " + innerWidth);
      }

      function checkScene({ id, dataset: { place = "sidebar", size = "large" } }) {
        const at = `${id} in ${document.documentElement.dataset.l} at ${innerWidth}px`;
        const scene = document.querySelector("#cards [role=tabpanel]:not([hidden]) .scene");
        const card = scene.querySelector(".card:not([aria-hidden])");
        const rail = scene.querySelector(".rail");
        if (scene.dataset.place !== place || card.dataset.size !== size || !card.closest(place === "sidebar" ? ".rail" : ".dock") ||
            card.closest("[role=tabpanel]").getAttribute("aria-labelledby") !== id) throw Error(`${at}: not in its preset form`);
        const edge = scene.getBoundingClientRect();
        const shown = [...scene.querySelectorAll(".card")].filter(each => each.offsetWidth);
        for (const each of shown) {
          const { top, right, bottom, left } = each.getBoundingClientRect();
          if (top < edge.top || bottom > edge.bottom || left < edge.left || right > edge.right || each.scrollWidth > each.clientWidth) {
            throw Error(`${at}: ${each.className} is clipped`);
          }
        }
        const names = shown.map(each => each.classList.item(each.classList.length - 1));
        // On phones a composer card shows without the side panel.
        const expected = [id.slice("cards-tab-".length)];
        if (rail.offsetWidth) expected.push("context", "cache", "speed");
        if (new Set(names).size !== names.length || expected.some(name => !names.includes(name))) {
          throw Error(`${at}: expected each of ${expected} once, found ${names}`);
        }
        if (size === "medium" && !rail.querySelector('.context[data-size="large"]')) throw Error(`${at}: the Context card is not large`);
        if (place === "sidebar" && !scene.querySelector('.dock .tasks[data-size="small"]')) throw Error(`${at}: no Background tag`);
      }
    });
  }
});

test("the card gallery plays only while it is watched, until a reader picks a card", async t => {
  const browser = await chromium.launch({ channel: "chrome" });
  t.after(() => browser.close());
  const context = await browser.newContext({ reducedMotion: "no-preference", hasTouch: true, viewport: { width: 1200, height: 900 } });
  const page = await context.newPage();
  await page.clock.install({ time: 0 });
  await page.goto(site);
  await page.clock.pauseAt(60_000);
  const play = page.locator("#cards-play");
  const after = ms => page.clock.runFor(ms);
  const state = () => page.evaluate(() => {
    const progress = document.querySelector("#cards-progress .progress");
    return {
      card: document.querySelector("#cards [aria-selected=true]").id.slice("cards-tab-".length),
      paused: document.getElementById("cards-play").classList.contains("paused"),
      step: progress?.checkVisibility() ? progress.querySelector(".head b").innerText.replace(/\s/g, "") : "",
    };
  });
  const expect = async (card, paused, step = "") => assert.deepEqual(await state(), { card, paused, step });
  // The page's own observer reports first, so its timers are set once this resolves.
  const look = selector => page.evaluate(target => new Promise(done => {
    document.querySelector(target).scrollIntoView({ block: "center", behavior: "instant" });
    new IntersectionObserver((_, observer) => {
      observer.disconnect();
      done();
    }).observe(document.querySelector("#cards .deck"));
  }), selector);
  const hide = hidden => page.evaluate(value => {
    Object.defineProperty(document, "hidden", { configurable: true, value });
    document.dispatchEvent(new Event("visibilitychange"));
  }, hidden);
  const still = () => page.evaluate(() => [scrollY, location.hash, document.activeElement.tagName]);

  // Off screen and in a hidden page it waits. In view, each card has its time.
  await after(20_000);
  await expect("context", false);
  await look("#cards .deck");
  const before = await still();
  await after(3100);
  await expect("context", false);
  await after(200);
  await expect("progress", false, "4/5");
  await after(1500);
  await expect("progress", false, "4/5");
  await after(300);
  await expect("progress", false, "5/5");
  await hide(true);
  await after(20_000);
  await expect("progress", false, "5/5");
  await hide(false);
  await after(3300);
  await expect("files", false);
  assert.deepEqual(await still(), before);
  await look(".top");
  await after(20_000);
  await expect("files", false);
  await look("#cards .deck");

  // A picked card stays, and Progress still finishes, once for each time it opens.
  await page.click("#cards-tab-progress");
  await expect("progress", true, "4/5");
  await after(1000);
  await page.click("#cards-tab-progress");
  await after(1000);
  await expect("progress", true, "4/5");
  await page.click("#cards-tab-context");
  await page.click("#cards-tab-progress");
  await after(1000);
  await page.mouse.move(5, 5);
  await after(500);
  await expect("progress", true, "4/5");
  await after(300);
  await expect("progress", true, "5/5");
  await after(20_000);
  await expect("progress", true, "5/5");
  assert.equal(await page.evaluate(() => location.hash), "#cards-tab-progress");
  await play.click();
  await expect("progress", false, "5/5");
  // The play button still has focus when the mouse moves back to the example.
  await page.hover("#cards .scene");
  await after(5000);
  await expect("progress", false, "5/5");
  await page.mouse.move(5, 5);
  await after(3300);
  await expect("files", false);
  assert.equal(await page.evaluate(() => location.hash), "#cards-tab-progress");

  // Opening the desktop close-up without scrolling must suspend the gallery.
  await page.evaluate(() => document.querySelector(".window a.on-light").click());
  await page.waitForSelector(".zoom[open]");
  await after(5000);
  await expect("files", false);
  await page.keyboard.press("Escape");

  // The keyboard moves focus with the card. A swipe picks the next one.
  await page.focus("#cards-tab-files");
  await after(5000);
  await expect("files", true);
  await page.keyboard.press("Home");
  await page.keyboard.press("ArrowLeft");
  await expect("mcp", true);
  assert.deepEqual((await still()).slice(1), ["#cards-tab-mcp", "BUTTON"]);
  assert.equal(await page.evaluate(() => document.activeElement.id), "cards-tab-mcp");
  await play.click();
  await expect("mcp", false);
  await page.evaluate(() => {
    const scene = document.querySelector("#cards .scene");
    for (const [type, clientX] of [["pointerdown", 300], ["pointerup", 200]]) {
      scene.dispatchEvent(new PointerEvent(type, { bubbles: true, isPrimary: true, pointerId: 7, pointerType: "touch", clientX }));
    }
  });
  await expect("context", true);
  await after(20_000);
  await expect("context", true);

  // Without movement nothing changes by itself.
  await play.click();
  await page.click("#motion");
  await look("#cards .deck");
  await after(20_000);
  await expect("context", false);
  assert.equal(await play.isVisible(), false);
  await page.click("#cards-tab-progress");
  await after(20_000);
  await expect("progress", true, "4/5");
  await page.click("#motion");
  await look("#cards .deck");
  await page.emulateMedia({ reducedMotion: "reduce" });
  await play.waitFor({ state: "hidden" });
  await after(20_000);
  await expect("progress", true, "4/5");
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await play.waitFor();
  await after(1800);
  await expect("progress", true, "5/5");

  // A link that names a card opens it and keeps it.
  await page.evaluate(() => { location.hash = "cards-tab-sources"; });
  await page.waitForSelector("#cards-sources", { state: "visible" });
  await page.reload();
  await look("#cards .deck");
  await after(20_000);
  await expect("sources", true);
});
