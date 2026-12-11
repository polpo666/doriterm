import {
  buildPairingDeepLink,
  buildPairingUrl,
  DEFAULT_PAIRING_WEB_ORIGIN,
  type PairingTarget,
} from "@doriface/crypto";

/** The pairing page on the operator's web origin or the hosted app. */
export function pairingPage(target: PairingTarget, webOrigin?: string): string {
  return buildPairingUrl({ ...target, webOrigin: webOrigin ?? DEFAULT_PAIRING_WEB_ORIGIN });
}

/** Machine joins also accept an origin-independent invite that can be passed to the host CLI. */
export function meshInviteLink(target: PairingTarget, webOrigin?: string): string {
  return webOrigin === undefined ? buildPairingDeepLink(target) : pairingPage(target, webOrigin);
}
