import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures.ts";
import { MACHINE_NAME } from "./machine.ts";
import { machineStateOf, STATE_BOUND_MS } from "./machine-switch.ts";
import { resetMeshDocs } from "./mesh-reset.ts";

// #3439: a mesh member's row says one calm line, keeps its raw words behind Details, and Disconnect asks before it
// exposes the reason inside Details.
test.use({ serviceWorkers: "block" });
test.beforeEach(() => resetMeshDocs());
test.afterEach(() => resetMeshDocs({ open: false }));

const group = (page: Page, id: string) => page.locator(`[data-mesh-group="${id}"]`);

async function openMesh(page: Page, theme?: "day" | "night"): Promise<void> {
  if (theme !== undefined)
    await page.addInitScript((chosen) => {
      localStorage.setItem("doriface.appearance", JSON.stringify({ theme: chosen, custom: [] }));
    }, theme);
  await expect.poll(() => machineStateOf(MACHINE_NAME), { timeout: STATE_BOUND_MS }).toBe("connected");
  await page.goto("/settings");
  await page
    .getByRole("tab", { name: "Machines" })
    .or(page.getByRole("button", { name: "Machines" }))
    .first()
    .click();
  await expect(group(page, "offline")).toBeVisible({ timeout: 20_000 });
}

for (const shot of [
  { name: "1440 light", width: 1440, height: 900, scheme: "light", theme: "day" },
  { name: "1440 dark", width: 1440, height: 900, scheme: "dark", theme: "night" },
  { name: "390 light", width: 390, height: 844, scheme: "light", theme: "day" },
  { name: "390 dark", width: 390, height: 844, scheme: "dark", theme: "night" },
] as const) {
  test(`an offline member reads one calm line, at ${shot.name} (#3439)`, async ({ page }, info) => {
    await page.emulateMedia({ colorScheme: shot.scheme });
    await page.setViewportSize({ width: shot.width, height: shot.height });
    await openMesh(page, shot.theme);
    expect(await page.evaluate(() => getComputedStyle(document.documentElement).colorScheme)).toContain(shot.scheme);
    const laptop = group(page, "offline").locator("[data-setting-row]").filter({ hasText: "laptop" });
    const status = laptop.locator("[data-member-status]");
    await expect(status).toContainText(/^Offline for 9d · Retrying in \d+m/);
    await expect(status).not.toContainText(/next try|4404|\/|--/);
    await expect(laptop.locator('[data-slot="technical-details"]')).not.toHaveAttribute("open", "");
    await laptop.getByText("Details", { exact: true }).click();
    await expect(laptop.locator('[data-slot="technical-details"] pre')).toContainText("no route to host");
    await expect(laptop.locator('[data-slot="technical-details"] pre')).toContainText("Fingerprint:");
    await page.screenshot({ path: info.outputPath(`mesh-row-${shot.name.replace(" ", "-")}.png`) });
  });
}
