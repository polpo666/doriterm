import { lazy, Suspense, useEffect } from "react";
import { trackOnboardingStep } from "../telemetry/track.ts";
import { QuietBusy } from "../terminal/quiet-busy.tsx";

const JoinLanding = lazy(() => import("./join-landing.tsx").then((module) => ({ default: module.JoinLanding })));

export function FirstRun() {
  useEffect(() => trackOnboardingStep("entry_shown"), []);
  return (
    <Suspense fallback={<QuietBusy label="Opening setup" text="Opening setup…" className="h-dvh bg-background" />}>
      <JoinLanding />
    </Suspense>
  );
}
