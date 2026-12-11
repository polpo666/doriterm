import { z } from "zod";
import { guardedLocalStorage, type StorageLike } from "../storage/guarded.ts";

const RELAY_CONFIG = "doriface.relay-deployment.v1";
const wsOrigin = z.string().transform((value, context) => {
  try {
    const url = new URL(value);
    if (url.protocol === "wss:" && url.href === `${url.origin}/`) return url.origin;
  } catch {
    // Let the schema report the invalid URL.
  }
  context.addIssue({ code: "custom", message: "Expected a WSS origin" });
  return z.NEVER;
});
const configSchema = z.object({
  defaultRelayUrl: wsOrigin.optional(),
  compatibleRelayUrls: z.array(wsOrigin).default([]),
});
type RelayDeployment = z.infer<typeof configSchema>;

export let relayDeployment: RelayDeployment = { compatibleRelayUrls: [] };

function lastDeployment(storage: StorageLike): RelayDeployment {
  try {
    const saved: unknown = JSON.parse(storage.getItem(RELAY_CONFIG) ?? "{}");
    const parsed = configSchema.safeParse(saved);
    if (parsed.success) return parsed.data;
  } catch {
    // Storage is optional when the browser opens offline or in a sandbox.
  }
  return { compatibleRelayUrls: [] };
}

export async function loadRelayDeployment(): Promise<void> {
  const storage = guardedLocalStorage();
  relayDeployment = lastDeployment(storage);
  try {
    const response = await fetch("/deployment.json", { cache: "no-store", signal: AbortSignal.timeout(2000) });
    if (!response.ok) return;
    const incoming: unknown = await response.json();
    const parsed = configSchema.safeParse(incoming);
    if (!parsed.success) return;
    relayDeployment = parsed.data;
    storage.setItem(RELAY_CONFIG, JSON.stringify(parsed.data));
  } catch {
    // Use the last valid deployment when the server cannot be reached.
  }
}
