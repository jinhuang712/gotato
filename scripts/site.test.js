// Run with Playwright and Chrome available: node --test scripts/site.test.js
const { test } = require("node:test");
const { resolve } = require("node:path");
const { pathToFileURL } = require("node:url");
const { chromium } = require("playwright");

test("the site restores one language and keeps controls and readings in view", async t => {
  const browser = await chromium.launch({ channel: "chrome" });
  t.after(() => browser.close());
  const page = await browser.newPage();
  await page.goto(pathToFileURL(resolve(__dirname, "../site/index.html")).href);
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

  async function checkCards(width) {
    await page.setViewportSize({ width, height: 800 });
    await page.evaluate(() => {
      const deck = document.querySelector("#cards .deck");
      const controls = deck.querySelector(".layout-controls");
      const scene = deck.querySelector(".scene");
      for (const language of document.querySelectorAll("[data-set]")) {
        language.click();
        checkLayout();
        for (const tab of document.querySelectorAll("#cards [role=tab]")) {
          tab.click();
          checkForms();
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
        const tabs = [...document.querySelectorAll("#cards [role=tab]")];
        if (tabs.at(-1).offsetTop !== tabs.at(-2).offsetTop) throw Error("The last tab is alone at " + innerWidth);
      }

      function checkForms() {
        for (const form of controls.querySelectorAll("[data-place]")) {
          form.click();
          if (scene.dataset.place === "composer") {
            checkScene();
            continue;
          }
          for (const size of controls.querySelectorAll("[data-size]:not([data-place])")) {
            size.click();
            checkScene();
          }
        }
      }

      function checkScene() {
        checkCard(".card:not([aria-hidden])");
        // On phones a composer preview omits the whole side panel.
        if (scene.querySelector(".rail").offsetWidth) {
          for (const name of [".context", ".cache", ".speed"]) checkCard(name);
        }
      }

      function checkCard(selector) {
        const cards = scene.querySelectorAll(selector);
        const edge = scene.getBoundingClientRect();
        const rect = cards[0]?.getBoundingClientRect();
        if (cards.length !== 1 || !rect.width || !rect.height || rect.top < edge.top ||
            rect.bottom > edge.bottom || rect.left < edge.left || rect.right > edge.right) {
          const choices = [...controls.querySelectorAll("[aria-pressed=true]")].map(button => button.innerText);
          throw Error(`${location.hash} ${choices.join(" ")} at ${innerWidth}px: expected one visible ${selector}`);
        }
      }
    });
  }
});
