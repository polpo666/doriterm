import { ToastProvider, ToastViewport, TooltipProvider } from "@doriface/ui";
import { RouterProvider } from "@tanstack/react-router";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { registerSW } from "virtual:pwa-register";
import { appearanceStore, startAppearance } from "./appearance/appearance.ts";
import { checkBaseline } from "./baseline.ts";
import { CrashProbe } from "./crash/crash-probe.ts";
import { CrashScreen } from "./crash/crash-screen.tsx";
import { RenderBoundary } from "./crash/render-boundary.tsx";
import { bootState } from "./connection/boot-state.ts";
import { captureRelayTraffic } from "./connection/relay-traffic.ts";
import { connectionStore } from "./connection/store.ts";
import { captureInstallPrompt } from "./device/install.ts";
import { TerminalStyle } from "./ghostty/terminal-style.tsx";
import { PAIR_PATH, pairingLink } from "./pair/link-capture.ts";
import { watchInteractions } from "./perf/interaction-watch.ts";
import { watchPointerKind } from "./layout/pointer-kind.ts";
import { startEdgeProbe } from "./pwa/edge-probe.ts";
import { removeServiceWorkers } from "./pwa/remove-service-workers.ts";
import { isNativeShell, paintAppBars } from "./native/shell.ts";
import { captureNotice, listenForAppNotices, listenForNotices } from "./push/notice-open.ts";
import { followConnection } from "./push/push-settings.ts";
import { useKeymapDispatcher } from "./keys/dispatcher.ts";
import { router } from "./router.tsx";
import { guardedSessionStorage } from "./storage/guarded.ts";
import { keepStorageOnceOpen } from "./storage/keep-storage.ts";
import { currentContainer, markWhenOpen, readStorageMark } from "./storage/storage-mark.ts";
import { reloadIntoWaitingWorker, resumeUpdate } from "./update/reload-into-waiting.ts";
import { updateStore } from "./update/update-store.ts";
import { startCrashReporting, startTelemetry } from "./telemetry/track.ts";
import { reportCrash } from "./telemetry/crash-sink.ts";
import { restoreMembership } from "./mesh/membership-lifecycle.ts";
import { followRoster } from "./mesh/roster-refresh.ts";
import { followMeshHeads } from "./mesh/roster-follow.ts";

// First: a browser below the baseline is told to update before the app starts or connects (#556).
checkBaseline();
startAppearance();
startTelemetry(connectionStore);
startCrashReporting();
captureInstallPrompt();
// Hover and layout motion follow the input of each event, not the device's primary pointer (#3459 P1).
watchPointerKind(document.documentElement);
captureRelayTraffic(location.search);
startEdgeProbe(location.search);
watchInteractions(
  String(import.meta.env["VITE_BUILD_SHA"] ?? "").slice(0, 9) ||
    String(import.meta.env["VITE_BUILD_VERSION"] || "local"),
);
/**
 * A tapped notification's pane opens in the workspace. Already there, nothing navigates: the pane's own open records
 * its entry (a phone's ?t=), so a push here left a dead list entry behind the terminal (#999). From another screen
 * (Settings) the workspace takes that screen's entry rather than adding one.
 */
const toWorkspace = (): void => {
  if (router.state.location.pathname !== "/") void router.navigate({ to: "/", replace: true });
};
const native = isNativeShell();
if (!native && (location.protocol === "https:" || location.protocol === "http:")) {
  // A new worker waits until Reload to update (the sidebar's Settings dot says one does), so no page is swapped mid-use.
  const updateDeps = {
    workers: navigator.serviceWorker,
    reload: () => location.reload(),
    storage: guardedSessionStorage(),
    after: (ms: number, run: () => void) => void setTimeout(run, ms),
  };
  registerSW({
    immediate: true,
    onNeedRefresh: () =>
      updateStore.set({
        run: () => void reloadIntoWaitingWorker(updateDeps),
      }),
  });
  void resumeUpdate(updateDeps);
  // A tapped notification opens the app at /?notice=<id>, or reaches an open window as a message.
  captureNotice();
  listenForNotices(toWorkspace);
  followConnection();
} else {
  void removeServiceWorkers();
  if (native) {
    void listenForAppNotices(toWorkspace);
    followConnection();
    // The app's status and navigation bars use the current theme.
    paintBars();
    appearanceStore.subscribe(paintBars);
    matchMedia("(prefers-color-scheme: dark)").addEventListener("change", paintBars);
  }
}
keepStorageOnceOpen(connectionStore);
void restoreMembership()
  .then(() => {
    followRoster();
    followMeshHeads();
    return connectionStore.start();
  })
  // A browser or Home Screen app that holds no identity asks whether it was paired before, so Join a mesh can say its
  // storage was cleared; the answer arrives before the route draws, so the notice never pops in after (#3114).
  .then(() => (!native && connectionStore.state.phase === "unconfigured" ? readStorageMark(currentContainer()) : null))
  .finally(() => bootState.settle());
if (!native) markWhenOpen(connectionStore);
/** Hands the page background to the iOS or Android shell, which paints the system bars around the page with it. */
function paintBars(): void {
  paintAppBars(getComputedStyle(document.documentElement).getPropertyValue("--background").trim());
}
// Leaving the pair route forgets the link; coming back without one asks for a link or code again.
router.subscribe("onResolved", ({ toLocation }) => {
  if (toLocation.pathname !== PAIR_PATH) pairingLink.set(null);
});
if (import.meta.env.DEV) void import("./dev-tools.ts");

const container = document.getElementById("root");
if (container === null) throw new Error("index.html has no #root");
function Keys() {
  useKeymapDispatcher();
  return null;
}

// Outside every provider: a render error that reaches here, from a provider too, shows the crash screen, not a blank window.
createRoot(container).render(
  <StrictMode>
    <RenderBoundary onError={reportCrash} fallback={(error) => <CrashScreen error={error} />}>
      <CrashProbe region="app" />
      <TooltipProvider>
        <ToastProvider>
          <TerminalStyle />
          <Keys />
          <RouterProvider router={router} />
          <ToastViewport />
        </ToastProvider>
      </TooltipProvider>
    </RenderBoundary>
  </StrictMode>,
);
