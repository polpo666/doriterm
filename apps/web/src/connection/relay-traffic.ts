import { parseTrafficClass, TRAFFIC_QUERY, type TrafficClass } from "@doriface/relay-client";
import { guardedLocalStorage, type StorageLike } from "../storage/guarded.ts";

/** Persisted opt-in relay traffic class (`test` or `internal`) for this browser or mobile device (#3463). */
export const RELAY_TRAFFIC_STORAGE_KEY = "doriface.relayTraffic";

function queryRelayTraffic(scope: object): string | null {
  const loc: unknown = Reflect.get(scope, "location");
  if (typeof loc !== "object" || loc === null) return null;
  const search: unknown = Reflect.get(loc, "search");
  if (typeof search !== "string" || search === "") return null;
  return new URLSearchParams(search).get(TRAFFIC_QUERY);
}

/**
 * Captures an explicit `?traffic=test`, `?traffic=internal`, or `?traffic=off` URL parameter into storage on boot so
 * a test run or an internal phone/browser can opt in once and carry the bucket across sessions.
 */
export function captureRelayTraffic(
  search: string,
  storage: StorageLike = guardedLocalStorage(),
): TrafficClass | undefined {
  const value = new URLSearchParams(search).get(TRAFFIC_QUERY);
  if (value === null) return parseTrafficClass(storage.getItem(RELAY_TRAFFIC_STORAGE_KEY));
  if (value === "off" || value === "clear" || value === "") {
    storage.removeItem(RELAY_TRAFFIC_STORAGE_KEY);
    return undefined;
  }
  const parsed = parseTrafficClass(value);
  if (parsed !== undefined) storage.setItem(RELAY_TRAFFIC_STORAGE_KEY, parsed);
  return parsed ?? parseTrafficClass(storage.getItem(RELAY_TRAFFIC_STORAGE_KEY));
}

/**
 * Resolves the optional relay traffic bucket for outbound client dials:
 * The page query takes precedence over the saved setting.
 * Normal users have none set and return `undefined`.
 */
export function resolveRelayTraffic(
  scope: object = globalThis,
  storage: StorageLike = guardedLocalStorage(),
): TrafficClass | undefined {
  const fromQuery = parseTrafficClass(queryRelayTraffic(scope));
  if (fromQuery !== undefined) return fromQuery;
  return parseTrafficClass(storage.getItem(RELAY_TRAFFIC_STORAGE_KEY));
}
