import type { RequestContext } from "./bindings.ts";
import { type Resolved, resolveChannel } from "./channel.ts";
import { isCounted, recordDownload, requestFacts } from "./datapoint.ts";
import { type Channel, hostManifestKey } from "./names.ts";
import { text } from "./serve-release.ts";

export const FEED_TTL = "public, max-age=60";

async function offeredOrRefusal(ctx: RequestContext, channel: Channel): Promise<Resolved | Response> {
  try {
    return (await resolveChannel(ctx.env.RELEASES, channel)) ?? text(404, `the ${channel} channel has no release yet`);
  } catch (error) {
    if (!(error instanceof Error)) throw error;
    return text(503, "release storage unavailable");
  }
}

const manifestVersion = (body: string): unknown => {
  try {
    const value: unknown = JSON.parse(body);
    return typeof value === "object" && value !== null ? Reflect.get(value, "version") : undefined;
  } catch (error) {
    if (error instanceof SyntaxError) return undefined;
    throw error;
  }
};

/**
 * The host's manifest and its detached Ed25519 signature, byte for byte as the release signed them. The Worker cannot
 * sign, so it serves the stored pair only while the manifest names the version the channel offers; between a pointer
 * move and its re-signed manifest (or after a yank) the answer is 503 and the host keeps the version it runs.
 */
export async function serveHostManifest(
  request: Request,
  ctx: RequestContext,
  channel: Channel,
  signature: boolean,
): Promise<Response> {
  const offered = await offeredOrRefusal(ctx, channel);
  if (offered instanceof Response) return offered;
  const key = hostManifestKey(offered.channel);
  const [manifest, sig] = await Promise.all([ctx.env.RELEASES.get(key), ctx.env.RELEASES.get(`${key}.sig`)]);
  if (manifest === null || sig === null) return text(404, `the ${channel} channel has no host manifest yet`);
  const body = await manifest.text();
  if (manifestVersion(body) !== offered.version) return text(503, "the host manifest is being updated");
  if (!signature && isCounted(request)) {
    recordDownload(ctx.env.DOWNLOADS, {
      kind: "check",
      route: "host-update",
      source: "r2",
      channel,
      version: offered.version,
      asset: "manifest.json",
      platform: "",
      ...requestFacts(request),
    });
  }
  const headers = {
    "Content-Type": signature ? "text/plain; charset=utf-8" : "application/json",
    "Cache-Control": FEED_TTL,
  };
  if (request.method === "HEAD") return new Response(null, { headers });
  return new Response(signature ? await sig.text() : body, { headers });
}
