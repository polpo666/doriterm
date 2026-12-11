import { Button, SettingRow, TechnicalDetails } from "@doriface/ui";
import { Monitor, Server } from "lucide-react";
import type { ReactNode } from "react";
import { hostFailure } from "../connection/host-failure.ts";
import { useConnection, useConnectionSettings, type ConnectionState } from "../connection/store.ts";
import { hostRouteOf } from "./host-route.ts";
import { sessionPathLabel } from "./session-path.ts";
import { linkFacts } from "./round-trip.ts";
import { useHostRoundTrip } from "./use-host-round-trip.ts";
import { admissionText, useAdmission } from "../mesh/admission.ts";
import { useBrowserMembership } from "../mesh/membership-state.ts";
import { MembershipDeviceSection } from "./membership-device.tsx";

function describe(state: ConnectionState): ReactNode {
  switch (state.phase) {
    case "open":
      // A session being carried on is not connected: say why the host is not back, once a dial has said (#496).
      if (state.resuming === true)
        return state.resumeFailure === undefined ? "Reconnecting" : hostFailure(state.resumeFailure);
      return "Connected";
    case "connecting":
      // A redial keeps saying why the host is not back, as a session being carried on does (#496, #3084).
      return state.lastFailure === undefined ? "Connecting" : hostFailure(state.lastFailure);
    case "failed":
      return (
        <>
          {hostFailure(state.error)}
          {/* The transport's own words (a close code) only behind a disclosure, for a report (#477, #3439). */}
          <TechnicalDetails details={state.error.message} label="the connection to this host" />
        </>
      );
    case "unconfigured":
      return "Not paired yet";
  }
}

function label(icon: ReactNode, text: string, prefix = "") {
  return (
    <span className="flex items-start gap-2 [&_svg:not([data-slot=spinner])]:size-4 [&_svg]:text-muted-foreground">
      {/* One line tall, so the icon centres on the text's first line however many lines the text takes. */}
      <span className="flex h-[1lh] shrink-0 items-center">{icon}</span>
      <span className="min-w-0">
        {prefix}
        {text}
      </span>
    </span>
  );
}

/** The browser and the host it connects through. */
function HostSection() {
  const state = useConnection();
  const settings = useConnectionSettings();
  const route = hostRouteOf(settings);
  const admission = useAdmission(settings.hostId);
  const roundTrip = useHostRoundTrip(state.phase === "open" ? state.connection : null);
  // The host names itself as it answers; that name is kept beside the paired host, so the row still names it once the
  // link drops or the page is loaded again while it is down (#496). The id is only left when no name was ever learned.
  const name = state.phase === "open" ? state.connection.hello.core.name : settings.hostName;
  const host = name !== "" ? name : settings.mode === "relay" ? settings.hostId || "No host" : settings.loopbackUrl;

  return (
    <>
      <SettingRow
        title={label(<Monitor aria-hidden />, "This browser")}
        description={state.phase === "open" ? admissionText(admission) : "Not in a mesh"}
        control={null}
      />
      <SettingRow
        title={label(<Server aria-hidden />, host, "Connected through ")}
        description={
          <>
            {describe(state)}
            {state.phase === "open" ? (
              <span className="block text-muted-foreground">
                {sessionPathLabel(state.path)}
                {linkFacts(state.connectMs, roundTrip).map((fact) =>
                  fact.kind === "connect" ? ` · connected in ${fact.ms} ms` : ` · ${fact.ms} ms round trip`,
                )}
              </span>
            ) : route.label === undefined ? null : (
              <span className="block text-muted-foreground">{route.label}</span>
            )}
          </>
        }
        control={null}
      />
      {/* A connected browser is in its machine's mesh or being added to it; it is not asked to join one (#3069). */}
      {state.phase !== "open" ? <Button render={<a href="/join" />}>Join a mesh</Button> : null}
    </>
  );
}

export function DevicesSection() {
  const mesh = useBrowserMembership();
  return mesh.phase !== "empty" ? <MembershipDeviceSection /> : <HostSection />;
}
