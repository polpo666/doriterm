import type { ByteLink } from "@doriface/client";
import { base64urlDecode, type SecureSession, secureLink } from "@doriface/crypto";
import { connectRelayClient, parseTrafficClass, type TrafficClass } from "@doriface/relay-client";
import { BROWSER_DEPS, type RelayDeps } from "../connection/relay-deps.ts";
import { resolveRelayTraffic } from "../connection/relay-traffic.ts";
import type { ConnectionSettings } from "../connection/settings.ts";
import { loopbackOnly } from "../connection/loopback-address.ts";
import { openWebSocketLink } from "../connection/ws-link.ts";
import { deviceStore, type KeyValueStore } from "../storage/idb.ts";
import { parsePushClientLine, type PushPrefs } from "@doriface/protocol";

/**
 * How to reach the host's push stream. The service worker cannot read localStorage, where the connection settings
 * live, so turning notifications on copies this much of them into the IndexedDB store that holds the device key.
 */
export type PushRoute =
  | {
      readonly mode: "relay";
      readonly relayUrl: string;
      readonly hostId: string;
      readonly hostKey: string;
      /** The identity this host's mesh knows the browser by (#2861); unset is the default identity. */
      readonly keySlot?: string | undefined;
      /** Optional traffic bucket copied for the service worker, which cannot read localStorage (#3463). */
      readonly traffic?: TrafficClass | undefined;
    }
  | { readonly mode: "loopback"; readonly pushUrl: string; readonly token: string };

const KEY = "push-route";

/** The loopback client's push stream sits beside its hc stream: `/v1/hc` -> `/v1/push`. */
export function routeOf(settings: ConnectionSettings): PushRoute {
  if (settings.mode === "relay") {
    const traffic = resolveRelayTraffic();
    return {
      mode: "relay",
      relayUrl: settings.relayUrl,
      hostId: settings.hostId,
      hostKey: settings.hostKey,
      ...(settings.keySlot === undefined ? {} : { keySlot: settings.keySlot }),
      ...(traffic === undefined ? {} : { traffic }),
    };
  }
  const url = new URL(settings.loopbackUrl);
  url.pathname = url.pathname.replace(/\/v1\/hc$/, "/v1/push");
  return { mode: "loopback", pushUrl: url.href, token: settings.token };
}

const isText = (value: unknown): value is string => typeof value === "string" && value !== "";

function parseRoute(value: unknown): PushRoute | undefined {
  if (typeof value !== "object" || value === null) return undefined;
  const get = (key: string): unknown => Reflect.get(value, key);
  const [relayUrl, hostId, hostKey, pushUrl, token, keySlot, rawTraffic] = [
    "relayUrl",
    "hostId",
    "hostKey",
    "pushUrl",
    "token",
    "keySlot",
    "traffic",
  ].map(get);
  const traffic = parseTrafficClass(rawTraffic);
  if (get("mode") === "relay" && isText(relayUrl) && isText(hostId) && isText(hostKey)) {
    return {
      mode: "relay",
      relayUrl,
      hostId,
      hostKey,
      ...(isText(keySlot) ? { keySlot } : {}),
      ...(traffic === undefined ? {} : { traffic }),
    };
  }
  if (get("mode") === "loopback" && isText(pushUrl) && isText(token)) return { mode: "loopback", pushUrl, token };
  return undefined;
}

export async function loadPushRoute(store: KeyValueStore = deviceStore): Promise<PushRoute | undefined> {
  return parseRoute(await store.get(KEY));
}

export const savePushRoute = (route: PushRoute | null, store: KeyValueStore = deviceStore): Promise<void> =>
  store.put(KEY, route);

const PREFS_KEY = "push-prefs";

/** The preferences last sent to the host, so the worker can carry them to a replaced subscription. */
export async function loadPushPrefs(store: KeyValueStore = deviceStore): Promise<PushPrefs | undefined> {
  const value = await store.get(PREFS_KEY);
  if (value === undefined || value === null) return undefined;
  try {
    const line = parsePushClientLine(JSON.stringify({ t: "prefs", endpoint: "https://prefs.invalid/", prefs: value }));
    return line.t === "prefs" ? line.prefs : undefined;
  } catch {
    return undefined;
  }
}

export const savePushPrefs = (prefs: PushPrefs, store: KeyValueStore = deviceStore): Promise<void> =>
  store.put(PREFS_KEY, prefs);

export const sameRoute = (a: PushRoute, b: PushRoute): boolean => JSON.stringify(a) === JSON.stringify(b);

const SUBPROTOCOL = "doriface.v1";
const TOKEN_PREFIX = "doriface.token.";

export interface PushLinkOptions {
  /** For tests: where the device key comes from; the browser's stored key otherwise (as `connect` takes it). */
  readonly deps?: RelayDeps | undefined;
}

/** Opens the push stream through the relay or the loopback gateway. */
export async function openPushLink(route: PushRoute, options: PushLinkOptions = {}): Promise<ByteLink> {
  if (route.mode === "loopback") {
    return openWebSocketLink(loopbackOnly(route.pushUrl, "push"), [SUBPROTOCOL, TOKEN_PREFIX + route.token]);
  }
  const deps = options.deps ?? BROWSER_DEPS;
  // One socket: a push session carries a request or two and closes, so a second and third socket would only add a Room
  // round trip to every notice and answer (#1418).
  const traffic = route.traffic ?? resolveRelayTraffic();
  const link = await connectRelayClient({
    relayUrl: route.relayUrl,
    hostId: route.hostId,
    bestOf: 1,
    ...(traffic === undefined ? {} : { traffic }),
  });
  try {
    return await pushSession(link, route, deps);
  } catch (error) {
    link.close();
    throw error;
  }
}

/** The push stream's session: it carries no early bytes, so it offers what the host's pin calls for without a key. */
async function pushSession(
  link: ByteLink,
  route: Extract<PushRoute, { readonly mode: "relay" }>,
  deps: RelayDeps,
): Promise<SecureSession> {
  const secure = await secureLink(link, {
    role: "initiator",
    hostId: route.hostId,
    staticKey: await deps.loadDeviceKey(route.keySlot),
    remoteStatic: base64urlDecode(route.hostKey),
    stream: "push",
    suite: await deps.pins.quietSuite(route.hostId),
  });
  await deps.pins.remember(route.hostId, secure.suiteRecord);
  return secure;
}
