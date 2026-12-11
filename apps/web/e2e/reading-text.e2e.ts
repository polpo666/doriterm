import { SHOTS, type Shot } from "./capture-shots.ts";
import { expect, test } from "./fixtures.ts";

/** The shot a test ran: its cleanup runs after the test whatever the outcome, so a later spec starts as the host did. */
let ran: Shot | undefined;
test.afterEach(() => {
  ran?.cleanup?.();
  ran = undefined;
});

test.use({ serviceWorkers: "block" });

// Every visible paragraph a person reads on desktop is at least 14 px. Code, key caps and labels inside
// controls, monospace identifiers and captions are not reading text (the same classification the visual gate uses).
test.describe("1440 day reading paragraphs", () => {
  test.use({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1, colorScheme: "light" });
  for (const name of ["settings", "settings-mesh", "settings-this device", "settings-terminal", "pair", "pair-code"]) {
    test(`${name} paragraphs are at least 14 px`, async ({ page }) => {
      const shot = SHOTS.find((entry) => entry.name === name);
      if (shot === undefined) throw new Error(`capture ${name} is missing`);
      ran = shot;
      await shot.run(page, "1440");
      await page.mouse.move(0, 0);
      await page.evaluate(() => document.fonts.ready);
      const { measured, small } = await page.evaluate(() => {
        const reading = [...document.querySelectorAll("body p, body p *")]
          .filter((el) => [...el.childNodes].some((node) => node.nodeType === 3 && node.textContent?.trim()))
          .filter(
            (el) => !el.closest("h1,h2,h3,h4,h5,h6,[role=heading],code,pre,kbd,samp,.term-row,.font-mono,figcaption"),
          )
          .filter((el) => !el.closest("button,[role=button],[role=tab],[role=menuitem],label,[role=alert]"))
          .filter((el) => {
            const style = getComputedStyle(el);
            const box = el.getBoundingClientRect();
            if (style.visibility !== "visible" || style.display === "none" || Number(style.opacity) === 0) return false;
            if (box.width < 2 || box.height < 2 || box.bottom <= 0 || box.top >= innerHeight) return false;
            if (box.right <= 0 || box.left >= innerWidth) return false;
            for (let parent = el.parentElement; parent; parent = parent.parentElement) {
              const parentStyle = getComputedStyle(parent);
              if (parentStyle.display === "none" || parentStyle.visibility === "hidden") return false;
              if (Number(parentStyle.opacity) === 0) return false;
            }
            return true;
          })
          .map((el) => ({ text: (el.textContent ?? "").trim().slice(0, 60), size: getComputedStyle(el).fontSize }));
        return { measured: reading.length, small: reading.filter((entry) => parseFloat(entry.size) < 14) };
      });
      // The screen has reading text to measure, so an empty list below means it is all large enough (#2356).
      expect(measured, `${name} has reading paragraphs to measure`).toBeGreaterThan(0);
      expect(small).toEqual([]);
    });
  }

  // A notice's title and explanation are reading text too, though the paragraph check above leaves alerts out.
  for (const name of ["storage-error", "pair-refused-4410"]) {
    test(`${name} notice text is at least 14 px`, async ({ page }) => {
      const shot = SHOTS.find((entry) => entry.name === name);
      if (shot === undefined) throw new Error(`capture ${name} is missing`);
      ran = shot;
      if (shot.storageFails === true) {
        await page.addInitScript(() => {
          IDBFactory.prototype.open = () => {
            throw new DOMException("IndexedDB is not available here", "InvalidStateError");
          };
        });
      }
      await shot.run(page, "1440");
      await page.evaluate(() => document.fonts.ready);
      const read = await page.evaluate(() =>
        [
          ...document.querySelectorAll(
            "div[role=alert] p, div[role=alert] p ~ div, div[role=status] p, div[role=status] p ~ div",
          ),
        ]
          .filter((el) => !el.closest(".sr-only,button,code,kbd,.font-mono") && (el.textContent ?? "").trim() !== "")
          .filter((el) => el.getBoundingClientRect().width > 1)
          .map((el) => ({ text: (el.textContent ?? "").trim().slice(0, 60), size: getComputedStyle(el).fontSize })),
      );
      expect(read.length, "a notice paragraph is on screen").toBeGreaterThan(0);
      expect(read.filter((entry) => parseFloat(entry.size) < 14)).toEqual([]);
    });
  }
});
