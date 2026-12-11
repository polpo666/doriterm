import { expect, test } from "./fixtures.ts";

test.use({ serviceWorkers: "block", viewport: { width: 1440, height: 900 } });

test("a browser labels the connected computer", async ({ page }, info) => {
  await page.goto("/");
  const connected = page.locator('[data-machine-header="studio"]');
  await expect(connected).toBeVisible({ timeout: 20_000 });
  await expect(connected).toContainText("connected");
  await expect(page.getByText("this machine", { exact: true })).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("workspace-device-context.png"), fullPage: true });
});
