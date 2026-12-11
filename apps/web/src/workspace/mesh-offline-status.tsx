import type { MeshUplink } from "@doriface/protocol";
import { StatusBarItem } from "@doriface/ui";
import { CloudOff } from "lucide-react";
import { formatAge } from "./model.ts";

/**
 * The uplink to say in the bar, or null: only one that will not come back by itself (stopped, or a state this page
 * cannot read), which the app restarts and, failing that, the person must. A redialing uplink comes back on its own and
 * this page still reaches its host meanwhile, so it says nothing (#2033).
 */
export function useMeshOffline(uplink: MeshUplink | undefined): MeshUplink | null {
  if (uplink === undefined || uplink.state === "up" || uplink.state === "reconnecting") return null;
  return uplink;
}

export function meshOfflineDetail(uplink: MeshUplink, now: number): string {
  const why = uplink.reason === null ? "" : ` (${uplink.reason})`;
  const head = `This machine has had no link to the relay for ${formatAge(Date.parse(uplink.since), now)}${why}, so the other devices in your mesh see it offline.`;
  switch (uplink.state) {
    case "reconnecting":
      return `${head} It keeps reconnecting.`;
    case "stopped":
    case "unknown":
    case "up":
      return `${head} It will not reconnect by itself: restart doriface-host.`;
  }
}

/**
 * Takes Connected's place while this machine's host is out of the mesh (#2378): this page reaches the host, but no other
 * device does, so Connected would say a state the mesh does not share.
 */
export function MeshOfflineStatus({ uplink }: { readonly uplink: MeshUplink }) {
  return (
    <span
      role="status"
      data-mesh-offline={uplink.state}
      className="flex min-w-0 items-center gap-2"
      title={meshOfflineDetail(uplink, Date.now())}
    >
      <StatusBarItem icon={<CloudOff aria-hidden />}>
        <span className="text-foreground">Mesh offline</span>
      </StatusBarItem>
    </span>
  );
}
