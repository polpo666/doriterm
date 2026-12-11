import { describe, expect, test } from "bun:test";
import type { Space } from "@doriface/ui";
import { groupSpaces, layoutMoveIndex, type RepoPlace } from "./repo-groups.ts";

const space = (id: string): Space => ({ id, name: id, tabs: 1 });
const repo = (name: string, linked: boolean): RepoPlace => ({ repo: name, linked });

describe("worktree groups", () => {
  test("puts linked checkouts below the first main checkout without changing their relative order", () => {
    const spaces = ["a-child-1", "b-main", "a-main", "b-child", "a-child-2", "a-main-again"].map(space);
    const places = new Map([
      ["a-child-1", repo("host-a", true)],
      ["a-main", repo("host-a", false)],
      ["a-child-2", repo("host-a", true)],
      ["a-main-again", repo("host-a", false)],
      ["b-main", repo("host-b", false)],
      ["b-child", repo("host-b", true)],
    ]);
    const rows = groupSpaces(spaces, places);
    expect(rows.map((row) => row.space.id)).toEqual([
      "b-main",
      "b-child",
      "a-main",
      "a-child-1",
      "a-child-2",
      "a-main-again",
    ]);
    expect(rows.find((row) => row.space.id === "a-main")?.children).toEqual(["a-child-1", "a-child-2"]);
    expect(rows.find((row) => row.space.id === "a-child-1")?.parent).toBe("a-main");
    expect(rows.find((row) => row.space.id === "a-main-again")?.children).toBeUndefined();
  });

  test("keeps orphaned, unknown and other-machine worktrees independent", () => {
    const spaces = ["main", "remote-child", "orphan", "unknown"].map(space);
    const places = new Map([
      ["main", repo("local:/repo", false)],
      ["remote-child", repo("remote:/repo", true)],
      ["orphan", repo("other", true)],
    ]);
    expect(groupSpaces(spaces, places)).toEqual(spaces.map((item) => ({ space: item })));
  });

  test("groups open linked checkouts under a repository heading when its main space is absent", () => {
    const spaces = ["a", "other", "b", "remote"].map(space);
    const places = new Map([
      ["a", { repo: "local:/project/.git", linked: true, main: "/project" }],
      ["b", { repo: "local:/project/.git", linked: true, main: "/project" }],
      ["remote", { repo: "remote:/project/.git", linked: true, main: "/project" }],
    ]);
    const grouped = groupSpaces(spaces, places);
    expect(grouped.map((row) => row.space.id)).toEqual(["a", "b", "other", "remote"]);
    expect(grouped[0]?.repository).toEqual({ id: "repo:local:/project/.git", name: "project", folder: "/project" });
    expect(grouped[1]?.parent).toBe(grouped[0]?.repository?.id);
    expect(grouped[3]?.repository?.id).not.toBe(grouped[0]?.repository?.id);
  });
});

describe("reordering grouped or collapsed rows", () => {
  test("maps a visible move back to the shared ungrouped layout", () => {
    const original = ["child", "other", "parent", "last"].map(space);
    const visible = ["other", "parent", "child", "last"].map(space);
    expect(layoutMoveIndex(original, visible, "other", 1)).toBe(2);
    expect(layoutMoveIndex(original, visible, "last", 0)).toBe(1);
    expect(layoutMoveIndex(original, visible, "parent", 1)).toBeNull();
  });
  test("does not use hidden child indexes when a group is folded", () => {
    const original = ["parent", "child", "other"].map(space);
    const visible = ["parent", "other"].map(space);
    expect(layoutMoveIndex(original, visible, "other", 0)).toBe(0);
    expect(layoutMoveIndex(original, visible, "parent", 1)).toBe(2);
  });
  test("moving an independent space across a grouped child moves past the group, without reparenting", () => {
    const original = ["parent", "child", "other"].map(space);
    const places = new Map([
      ["parent", repo("repo", false)],
      ["child", repo("repo", true)],
    ]);
    const grouped = groupSpaces(original, places);
    expect(layoutMoveIndex(original, original, "other", 1, grouped)).toBe(0);
    expect(layoutMoveIndex(original, original, "child", 2, grouped)).toBeNull();
    expect(layoutMoveIndex(original, original, "parent", 1, grouped)).toBeNull();
  });
});
