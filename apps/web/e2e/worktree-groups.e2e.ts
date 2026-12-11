import { execFileSync } from "node:child_process";
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { endAgent } from "./agents.ts";
import { E2E_HOST_ENV } from "./config.ts";
import { expect, test } from "./fixtures.ts";
import { seedSpaces } from "./layout-doc.ts";
import { readSavedEnv } from "./saved-env.ts";

const testChrome = process.env["DORITERM_TEST_CHROME"];
test.use({
  serviceWorkers: "block",
  ...(testChrome === undefined ? {} : { launchOptions: { executablePath: testChrome } }),
});

const git = (cwd: string, ...args: string[]): void => {
  execFileSync("git", ["-c", "user.name=e2e", "-c", "user.email=e2e@example.invalid", ...args], {
    cwd,
    stdio: "ignore",
    env: { ...process.env, GIT_CONFIG_GLOBAL: "/dev/null", GIT_CONFIG_NOSYSTEM: "1" },
  });
};

test("worktrees follow their repository, collapse, expand, and remain usable after reload", async ({
  page,
}, testInfo) => {
  const root = testInfo.outputPath("repos");
  const main = join(root, "main");
  const childA = join(root, "child-a");
  const childB = join(root, "child-b");
  const other = join(root, "other");
  mkdirSync(main, { recursive: true });
  mkdirSync(other, { recursive: true });
  git(main, "init", "-q", "-b", "main");
  writeFileSync(join(main, "README"), "e2e\n");
  git(main, "add", "README");
  git(main, "commit", "-q", "-m", "initial");
  git(main, "worktree", "add", "-q", "-b", "feature-a", childA);
  git(main, "worktree", "add", "-q", "-b", "feature-b", childB);
  git(other, "init", "-q", "-b", "main");
  const folders = [
    ["child-a", childA],
    ["other", other],
    ["main", main],
    ["child-b", childB],
  ] as const;
  const { hc, env } = readSavedEnv(E2E_HOST_ENV);
  const addresses: string[] = [];
  try {
    const spaces = folders.map(([name, folder]) => {
      const out = execFileSync(
        hc,
        [
          "run",
          "--bg",
          "--json",
          "--name",
          `group-${name}`,
          "--cwd",
          name === "main" ? other : name === "other" ? main : folder,
          "--",
          "sleep",
          "3600",
        ],
        {
          env: { ...process.env, ...env },
          encoding: "utf8",
        },
      );
      const result: unknown = JSON.parse(out);
      if (typeof result !== "object" || result === null || typeof Reflect.get(result, "address") !== "string")
        throw new Error("no terminal address");
      const address: string = Reflect.get(result, "address");
      addresses.push(address);
      return { id: `spc-${name}`, name, folder, tabs: [{ id: `tb-${name}`, name: "", terminal: address }] };
    });
    seedSpaces(spaces);
    await page.goto("/");
    const sidebar = page.getByRole("region", { name: "Spaces" });
    const group = sidebar.getByRole("button", { name: "Collapse main worktrees" });
    await expect(group).toBeVisible({ timeout: 30_000 });
    const order = async () =>
      sidebar
        .locator("[data-space-name]")
        .evaluateAll((rows) => rows.map((row) => row.getAttribute("data-space-name")));
    await expect.poll(order).toEqual(["other", "main", "child-a", "child-b"]);
    await group.click();
    await expect(sidebar.getByRole("button", { name: "Expand main worktrees" })).toBeVisible();
    await expect.poll(order).toEqual(["other", "main"]);
    await page.reload();
    const expand = sidebar.getByRole("button", { name: "Expand main worktrees" });
    await expect(expand).toBeVisible({ timeout: 30_000 });
    await expect.poll(order).toEqual(["other", "main"]);
    await expand.click();
    await expect.poll(order).toEqual(["other", "main", "child-a", "child-b"]);
    const childBRow = sidebar.locator('[data-space-name="child-b"]');
    await childBRow.hover();
    await sidebar.getByRole("button", { name: "More for child-b" }).click();
    await page.getByRole("menuitem", { name: "Move up" }).click();
    await expect.poll(order).toEqual(["other", "main", "child-b", "child-a"]);
    const mainRow = sidebar.locator('[data-space-name="main"]');
    await mainRow.hover();
    await sidebar.getByRole("button", { name: "More for main" }).click();
    await page.getByRole("menuitem", { name: "Move up" }).click();
    await expect.poll(order).toEqual(["main", "child-b", "child-a", "other"]);

    // The sidebar creates a worktree from the chosen project and opens it as a space.
    await mainRow.hover();
    await sidebar.getByRole("button", { name: "More for main" }).click();
    await page.getByRole("menuitem", { name: "New worktree…" }).click();
    const create = page.getByRole("dialog", { name: "New worktree of main" });
    await create.getByRole("textbox", { name: "Branch name" }).fill("sidebar/new");
    await create.getByRole("button", { name: "Create" }).click();
    await expect(create).toHaveCount(0, { timeout: 15_000 });
    const made = sidebar.locator('[data-space-name="sidebar-new"]');
    await expect(made).toBeVisible({ timeout: 30_000 });
    expect(execFileSync("git", ["branch", "--list", "sidebar/new"], { cwd: main, encoding: "utf8" })).toContain(
      "sidebar/new",
    );

    // Dirty checkouts remain open and untouched; a clean one closes and is removed without deleting its branch.
    writeFileSync(join(childA, "untracked"), "keep me\n");
    const childARow = sidebar.locator('[data-space-name="child-a"]');
    await childARow.hover();
    await sidebar.getByRole("button", { name: "More for child-a" }).click();
    await page.getByRole("menuitem", { name: "Remove worktree…" }).click();
    const dirty = page.getByRole("dialog", { name: "Remove worktree child-a?" });
    await dirty.getByRole("button", { name: "Remove" }).click();
    await expect(dirty.getByRole("alert")).toContainText("uncommitted changes");
    await dirty.getByRole("button", { name: "Cancel" }).click();
    await expect(childARow).toBeVisible();

    await made.hover();
    await sidebar.getByRole("button", { name: "More for sidebar-new" }).click();
    await page.getByRole("menuitem", { name: "Remove worktree…" }).click();
    const remove = page.getByRole("dialog", { name: "Remove worktree sidebar-new?" });
    await remove.getByRole("button", { name: "Remove" }).click();
    await expect(remove).toHaveCount(0, { timeout: 15_000 });
    await expect(made).toHaveCount(0, { timeout: 15_000 });
    expect(execFileSync("git", ["worktree", "list", "--porcelain"], { cwd: main, encoding: "utf8" })).not.toContain(
      "refs/heads/sidebar/new",
    );
    expect(execFileSync("git", ["branch", "--list", "sidebar/new"], { cwd: main, encoding: "utf8" })).toContain(
      "sidebar/new",
    );

    const child = sidebar.locator('[data-space-name="child-a"]').getByRole("button", { name: /^child-a/ });
    await child.click();
    await expect(child).toHaveAttribute("aria-current", "true");
  } finally {
    for (const address of addresses) endAgent("host", address);
  }
});

test("worktrees stay grouped when the main checkout has no open space", async ({ page }, testInfo) => {
  const root = testInfo.outputPath("orphan-repos");
  const main = join(root, "project");
  const first = join(root, "first");
  const second = join(root, "second");
  mkdirSync(main, { recursive: true });
  git(main, "init", "-q", "-b", "main");
  writeFileSync(join(main, "README"), "e2e\n");
  git(main, "add", "README");
  git(main, "commit", "-q", "-m", "initial");
  git(main, "worktree", "add", "-q", "-b", "first", first);
  git(main, "worktree", "add", "-q", "-b", "second", second);
  const { hc, env } = readSavedEnv(E2E_HOST_ENV);
  const addresses: string[] = [];
  try {
    const spaces = [
      ["first", first],
      ["second", second],
    ].map(([name, folder]) => {
      const out = execFileSync(
        hc,
        ["run", "--bg", "--json", "--name", `orphan-${name}`, "--cwd", folder ?? "", "--", "sleep", "3600"],
        {
          env: { ...process.env, ...env },
          encoding: "utf8",
        },
      );
      const result: unknown = JSON.parse(out);
      if (typeof result !== "object" || result === null || typeof Reflect.get(result, "address") !== "string")
        throw new Error("no terminal address");
      const address: string = Reflect.get(result, "address");
      addresses.push(address);
      return {
        id: `spc-${name}`,
        name: name ?? "",
        folder: folder ?? "",
        tabs: [{ id: `tb-${name}`, name: "", terminal: address }],
      };
    });
    seedSpaces(spaces);
    await page.goto("/");
    const sidebar = page.getByRole("region", { name: "Spaces" });
    const collapse = sidebar.getByRole("button", { name: "Collapse project worktrees" });
    await expect(collapse).toBeVisible({ timeout: 30_000 });
    const firstRow = sidebar.locator('[data-space-name="first"]');
    const secondRow = sidebar.locator('[data-space-name="second"]');
    await expect(firstRow).toBeVisible();
    await expect(secondRow).toBeVisible();
    await collapse.click();
    await expect(firstRow).toHaveCount(0);
    await expect(secondRow).toHaveCount(0);
    await sidebar.getByRole("button", { name: "Expand project worktrees" }).click();
    await expect(firstRow).toBeVisible();
    await expect(secondRow).toBeVisible();
    await firstRow.getByRole("button", { name: /^first/ }).click();
    await expect(firstRow.getByRole("button", { name: /^first/ })).toHaveAttribute("aria-current", "true");
  } finally {
    for (const address of addresses) endAgent("host", address);
  }
});
