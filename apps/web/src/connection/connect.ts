import { HcConnection } from "@doriface/client";
import type { ByteLink } from "@doriface/client";
import { type ClientSuite, earlyAllowed, type SecureSession } from "@doriface/crypto";
import { clientSocketCount, connectRelayClient } from "@doriface/relay-client";
import { type DialBudget, relayUpgrades } from "./relay-dial-budget.ts";
import { BROWSER_DEPS, type RelayDeps } from "./relay-deps.ts";
import { resolveRelayTraffic } from "./relay-traffic.ts";
import { DeviceNotPairedError, openSessionOn } from "./session-open.ts";
import type { ResumableSession } from "./session-resume.ts";
import type { ConnectionSettings } from "./settings.ts";
import { loopbackOnly } from "./loopback-address.ts";
import { answersWithoutToken, refusedWithoutCode } from "./loopback-probe.ts";
import { openWebSocketLink } from "./ws-link.ts";

const SUBPROTOCOL = "doriface.v1";
const TOKEN_PREFIX = "doriface.token.";

export { DeviceNotPairedError };

/**
 * This computer's host is there and turned this page's loopback token down: it was started again with a new one. Dialing
 * again with the same token cannot help; the new token can (#2003).
 */
export class LoopbackTokenError extends Error {
  override readonly name = "LoopbackTokenError";
  constructor() {
    super("This computer's host no longer accepts this page's token. Set the token it prints now in Settings.");
  }
}

/** Which transport carried the session, so the workspace can say Relay or Loopback (#446 §5). */
export type ConnectionPath = "relay" | "loopback";

/** A session that opened, and the path it opened on; its session keeps the relay link resumable. */
export interface OpenConnection {
  readonly connection: HcConnection;
  readonly path: ConnectionPath;
  /**
   * The encrypted session under the connection and how to dial its path again, so a dropped socket is carried on
   * instead of the session being opened anew (contract v1.11). Absent on the loopback path, which has no session.
   */
  readonly session?: ResumableSession | undefined;
}

export interface OpenOptions {
  /**
   * How long the whole attempt may take before it fails and everything it opened is closed (#653). The store grows this
   * after an attempt times out, so a slower path still gets a chance while a dead one cannot hold the UI.
   */
  readonly deadlineMs?: number | undefined;
  /**
   * How many relay sockets to race (`RELAY_BEST_OF` = 3 on initial connects; 1 on reconnect retries and after 4404
   * HostOffline so offline probes never open 3 simultaneous sockets).
   */
  readonly bestOf?: number | undefined;
}

/** Opens a framed herdr-core connection through the relay or an explicit loopback gateway. */
export async function connect(
  settings: ConnectionSettings,
  signal?: AbortSignal,
  deps: RelayDeps = BROWSER_DEPS,
  options: OpenOptions = {},
): Promise<OpenConnection> {
  const deadlineMs = options.deadlineMs;
  if (deadlineMs === undefined) return openOnPath(settings, signal, deps, options);
  return withinDeadline(settings, signal, deps, options, deadlineMs);
}

/**
 * The attempt bounded by `deadlineMs`: when it runs out, or the caller cancels, the attempt fails at once and anything
 * that arrives afterwards is closed instead of adopted (#653). Every step the attempt runs takes the controller's
 * signal, so a dial or handshake still in flight is closed rather than left to its own timeout.
 */
async function withinDeadline(
  settings: ConnectionSettings,
  signal: AbortSignal | undefined,
  deps: RelayDeps,
  options: OpenOptions,
  deadlineMs: number,
): Promise<OpenConnection> {
  const deadline = new AbortController();
  const fail = (reason: unknown): void => deadline.abort(reason instanceof Error ? reason : new Error(String(reason)));
  const timer = setTimeout(() => fail(new Error(`no session within ${deadlineMs} ms`)), deadlineMs);
  const onCaller = (): void => fail(signal?.reason);
  if (signal?.aborted === true) onCaller();
  else signal?.addEventListener("abort", onCaller, { once: true });
  const attempt = openOnPath(settings, deadline.signal, deps, options);
  try {
    return await Promise.race([
      attempt,
      new Promise<never>((_, reject) => {
        const onExpire = (): void => reject(deadline.signal.reason);
        if (deadline.signal.aborted) onExpire();
        else deadline.signal.addEventListener("abort", onExpire, { once: true });
      }),
    ]);
  } finally {
    clearTimeout(timer);
    signal?.removeEventListener("abort", onCaller);
    void attempt.then(
      (opened) => {
        if (deadline.signal.aborted) opened.connection.close();
        return undefined;
      },
      () => undefined,
    );
  }
}

async function openOnPath(
  settings: ConnectionSettings,
  signal: AbortSignal | undefined,
  deps: RelayDeps,
  options: OpenOptions,
): Promise<OpenConnection> {
  if (settings.mode === "loopback") {
    const url = loopbackOnly(settings.loopbackUrl, "hc");
    const link = await openWebSocketLink(
      url,
      [SUBPROTOCOL, TOKEN_PREFIX + settings.token],
      signal === undefined ? {} : { signal },
    ).catch(async (error: unknown) => {
      if (refusedWithoutCode(error) && (await answersWithoutToken(url, signal))) throw new LoopbackTokenError();
      throw error;
    });
    return { connection: await HcConnection.open(link, signal === undefined ? {} : { signal }), path: "loopback" };
  }
  // The host's pin (contract v1.14) decides the relay session's handshake; a 4414 is tried once more with session-pq-eph.
  return deps.pins.dial(
    settings.hostId,
    (suite) => openRelayConnection(settings, signal, deps, options, suite),
    (opened) => opened.session?.secure,
  );
}

async function openRelayConnection(
  settings: ConnectionSettings,
  signal: AbortSignal | undefined,
  deps: RelayDeps,
  options: OpenOptions,
  suite: ClientSuite,
): Promise<OpenConnection> {
  signal?.throwIfAborted();
  const relayed = await openRelaySession(settings, deps, signal, options.bestOf, suite);
  const helloSent = earlyAllowed(suite);
  const connection = await HcConnection.open(relayed, { helloSent, ...(signal === undefined ? {} : { signal }) });
  return {
    connection,
    path: "relay",
    // A resume carries a session on, so it needs no race for the nearest socket: one socket, one upgrade of the budget.
    session: {
      secure: relayed,
      redial: (again) => dialRelay(settings, again, deps.dials ?? relayUpgrades, 1, deps.createSocket),
    },
  };
}

/**
 * A relay socket to the host: the session's first (the nearest of up to 3), and each one a resume carries it on over
 * (`bestOf` 1: one socket, since the relay charges every socket of an unproven dial to the page's source, #2928 review).
 * Every dial first takes its sockets from the page's upgrade budget, so fresh connects and resumes together stay under
 * the relay's per-source limit (#2933 review).
 */
async function dialRelay(
  settings: ConnectionSettings,
  signal: AbortSignal | undefined,
  dials: DialBudget,
  bestOf?: number,
  createSocket?: RelayDeps["createSocket"],
): Promise<ByteLink> {
  const traffic = resolveRelayTraffic();
  const options = {
    relayUrl: settings.relayUrl,
    hostId: settings.hostId,
    ...(signal === undefined ? {} : { signal }),
    ...(bestOf === undefined ? {} : { bestOf }),
    ...(traffic === undefined ? {} : { traffic }),
    ...(createSocket === undefined ? {} : { createSocket }),
  };
  await dials.acquire(clientSocketCount(options), signal);
  return connectRelayClient(options);
}

async function openRelaySession(
  settings: ConnectionSettings,
  deps: RelayDeps,
  signal: AbortSignal | undefined,
  bestOf: number | undefined,
  suite: ClientSuite,
): Promise<SecureSession> {
  return openSessionOn(
    await dialRelay(settings, signal, deps.dials ?? relayUpgrades, bestOf, deps.createSocket),
    settings,
    deps,
    suite,
  );
}
