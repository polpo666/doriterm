import { useSyncExternalStore } from "react";
import { guardedLocalStorage } from "../storage/guarded.ts";

const KEY = "doriface.worktree-folds";
function load(): readonly string[] {
  try {
    const value: unknown = JSON.parse(guardedLocalStorage().getItem(KEY) ?? "[]");
    return Array.isArray(value) ? value.filter((item): item is string => typeof item === "string") : [];
  } catch {
    return [];
  }
}
let folded = load();
const listeners = new Set<() => void>();
const subscribe = (listener: () => void): (() => void) => {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
};
const snapshot = (): readonly string[] => folded;
const toggle = (id: string): void => {
  folded = folded.includes(id) ? folded.filter((item) => item !== id) : [...folded, id];
  try {
    guardedLocalStorage().setItem(KEY, JSON.stringify(folded));
  } finally {
    for (const listener of listeners) listener();
  }
};

export function useRepoFolds(): readonly [readonly string[], (id: string) => void] {
  return [useSyncExternalStore(subscribe, snapshot), toggle];
}
