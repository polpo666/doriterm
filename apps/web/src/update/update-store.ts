import { useSyncExternalStore } from "react";

/** A waiting service worker that Settings can activate. */
export interface PendingUpdate {
  readonly run: () => void;
}

class UpdateStore {
  #pending: PendingUpdate | null = null;
  #listeners = new Set<() => void>();
  get pending(): PendingUpdate | null {
    return this.#pending;
  }
  subscribe = (listener: () => void): (() => void) => {
    this.#listeners.add(listener);
    return () => this.#listeners.delete(listener);
  };
  set(pending: PendingUpdate | null): void {
    this.#pending = pending;
    for (const listener of this.#listeners) listener();
  }
}

export const updateStore = new UpdateStore();

export function usePendingUpdate(): PendingUpdate | null {
  return useSyncExternalStore(updateStore.subscribe, () => updateStore.pending);
}
