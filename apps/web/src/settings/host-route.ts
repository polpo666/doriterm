import type { ConnectionSettings } from "../connection/settings.ts";

/** How this app reaches its host: the relay, or the plaintext loopback gateway a development build uses. */
export type HostRoute = "relay" | "loopback";

export interface HostRouteText {
  readonly route: HostRoute;
  /** The relay's host name or the loopback address, as a person reads it. */
  readonly address: string;
  /** One line under the host's name, or undefined while no host is paired to name a route to. */
  readonly label: string | undefined;
}

type RouteSettings = Pick<ConnectionSettings, "mode" | "relayUrl" | "loopbackUrl" | "hostId">;

/** A relay or an origin as people read it: its host, without the scheme. */
const addressOf = (url: string): string => (URL.canParse(url) ? new URL(url).host : url);

export function hostRouteOf(settings: RouteSettings): HostRouteText {
  if (settings.mode === "loopback") {
    const address = addressOf(settings.loopbackUrl);
    return { route: "loopback", address, label: `Loopback ${address} · plain text, for development` };
  }
  const address = addressOf(settings.relayUrl);
  if (settings.hostId === "") return { route: "relay", address, label: undefined };
  return { route: "relay", address, label: `Through the relay ${address} · end-to-end encrypted` };
}
