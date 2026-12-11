import { useSyncExternalStore } from "react";
import { guardedLocalStorage, type StorageLike } from "../storage/guarded.ts";

/**
 * The kinds of link a terminal shows that can open: web pages and email addresses (`openableLink`), and file paths on
 * the terminal's machine, which open in a viewer pane (text, image or PDF by extension).
 */
export type LinkKind = "web" | "email" | "file";

/** Where a link of a kind goes: opened at once, a menu with Open and Copy, or copied. */
export type LinkTarget = "open" | "ask" | "copy";

export type LinkTargets = Readonly<Record<LinkKind, LinkTarget>>;

export const DEFAULT_TARGETS: LinkTargets = { web: "open", email: "open", file: "open" };

export const LINK_KINDS: readonly LinkKind[] = ["web", "email", "file"];

const isTarget = (value: unknown): value is LinkTarget => LINK_TARGETS.some((target) => target === value);

/** The kind of an href that may open; null for any other (it never opens, whatever the setting). */
export function linkKind(href: string): LinkKind | null {
  const scheme = URL.parse(href)?.protocol;
  if (scheme === "http:" || scheme === "https:") return "web";
  if (scheme === "mailto:") return "email";
  return null;
}

/** The label shown for a link target. */
export function targetLabel(kind: LinkKind, target: LinkTarget): string {
  if (target === "ask") return "Ask";
  if (target === "copy") return kind === "web" ? "Copy link" : kind === "email" ? "Copy address" : "Copy path";
  if (kind === "email") return "Mail app";
  if (kind === "file") return "Viewer pane";
  return "New tab";
}

export const LINK_TARGETS = ["open", "ask", "copy"] as const;

const KEY = "link-targets";

type Chosen = Partial<Record<LinkKind, LinkTarget>>;

/** The choices a person made, each kept only when it is a known target. */
function reviveChosen(raw: string | null): Chosen {
  let parsed: unknown = null;
  try {
    parsed = raw === null ? null : JSON.parse(raw);
  } catch {
    parsed = null;
  }
  const stored = typeof parsed === "object" && parsed !== null ? parsed : {};
  const chosen: Chosen = {};
  for (const kind of LINK_KINDS) {
    const value: unknown = Reflect.get(stored, kind);
    if (isTarget(value)) chosen[kind] = value;
    else if (value === "pane" && kind === "web") chosen.web = "open";
  }
  return chosen;
}

/** The stored choices, each kept only when it is a known target; anything else reads as its default. */
export const reviveTargets = (raw: string | null): LinkTargets => ({ ...DEFAULT_TARGETS, ...reviveChosen(raw) });

/**
 * This device's choices: read once, written on each change, and every reader told. Only what a person chose is
 * saved, so a kind they never set follows the default as it changes (#3201).
 */
export class LinkTargetStore {
  #chosen: Chosen;
  #targets: LinkTargets;
  readonly #listeners = new Set<() => void>();
  readonly #storage: StorageLike;

  constructor(storage: StorageLike) {
    this.#storage = storage;
    this.#chosen = reviveChosen(storage.getItem(KEY));
    this.#targets = { ...DEFAULT_TARGETS, ...this.#chosen };
  }

  get targets(): LinkTargets {
    return this.#targets;
  }

  subscribe = (listener: () => void): (() => void) => {
    this.#listeners.add(listener);
    return () => this.#listeners.delete(listener);
  };

  set(kind: LinkKind, target: LinkTarget): void {
    if (this.#chosen[kind] === target) return;
    this.#chosen = { ...this.#chosen, [kind]: target };
    this.#targets = { ...DEFAULT_TARGETS, ...this.#chosen };
    this.#storage.setItem(KEY, JSON.stringify(this.#chosen));
    for (const listener of this.#listeners) listener();
  }
}

export const linkTargetStore = new LinkTargetStore(guardedLocalStorage());

export function useLinkTargets(store: LinkTargetStore = linkTargetStore): LinkTargets {
  return useSyncExternalStore(store.subscribe, () => store.targets);
}
