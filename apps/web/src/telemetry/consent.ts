import {
  type ClientForgetResult,
  DEFAULT_TELEMETRY_PREFERENCES,
  type TelemetryAttributes,
  type TelemetryPreferences,
  type TelemetryStatus,
} from "@doriface/telemetry";

/** The telemetry client for this page. */
export interface TelemetryBackend {
  readonly initial: TelemetryStatus;
  status(): Promise<TelemetryStatus>;
  setPreferences(preferences: TelemetryPreferences): Promise<TelemetryStatus>;
  forget(): Promise<ClientForgetResult>;
  /** Settles true once the client queued the event; false when consent, a gate or the schema kept it out. */
  track(eventName: string, attributes: TelemetryAttributes): Promise<boolean>;
}

/** What a surface shows before it has read its client: collection off, no first-run prompt. */
export const DISABLED_TELEMETRY_STATUS: TelemetryStatus = {
  ...DEFAULT_TELEMETRY_PREFERENCES,
  featureEnabled: false,
  analyticsAllowed: false,
  sentryAllowed: false,
  gateReason: "feature_disabled",
  ciOrTest: false,
  envDisabled: false,
  sentryEnvDisabled: false,
  queuedCount: 0,
  hasInstallId: false,
  endpoint: "",
};

export interface TelemetryConsentSnapshot {
  readonly status: TelemetryStatus;
  readonly usageOn: boolean;
  readonly crashOn: boolean;
  readonly showFirstRunConsent: boolean;
}

function snapshotOf(status: TelemetryStatus): TelemetryConsentSnapshot {
  const accepted = status.consent === "accepted";
  return {
    status,
    usageOn: accepted && status.analyticsEnabled && !status.envDisabled,
    crashOn: accepted && status.crashReportingEnabled && !status.sentryEnvDisabled,
    showFirstRunConsent:
      status.featureEnabled && status.consent === "unset" && !(status.envDisabled && status.sentryEnvDisabled),
  };
}

/** Reactive consent state for the UI; every change goes through the surface's one SDK client. */
export class TelemetryConsentStore {
  readonly #backend: TelemetryBackend;
  readonly #listeners = new Set<() => void>();
  #snapshot: TelemetryConsentSnapshot;

  constructor(backend: TelemetryBackend) {
    this.#backend = backend;
    this.#snapshot = snapshotOf(backend.initial);
  }

  get snapshot(): TelemetryConsentSnapshot {
    return this.#snapshot;
  }

  subscribe = (listener: () => void): (() => void) => {
    this.#listeners.add(listener);
    return () => this.#listeners.delete(listener);
  };

  async refresh(): Promise<void> {
    this.#publish(await this.#backend.status());
  }

  async choose(choice: { readonly usageAnalytics: boolean; readonly crashReporting: boolean }): Promise<void> {
    const answer = await this.#backend.setPreferences({
      consent: choice.usageAnalytics || choice.crashReporting ? "accepted" : "declined",
      analyticsEnabled: choice.usageAnalytics,
      crashReportingEnabled: choice.crashReporting,
      updatedAt: new Date().toISOString(),
    });
    this.#publish(answer);
  }

  setUsageAnalytics(on: boolean): Promise<void> {
    return this.choose({ usageAnalytics: on, crashReporting: this.#snapshot.crashOn });
  }

  setCrashReporting(on: boolean): Promise<void> {
    return this.choose({ usageAnalytics: this.#snapshot.usageOn, crashReporting: on });
  }

  declineAll(): Promise<void> {
    return this.choose({ usageAnalytics: false, crashReporting: false });
  }

  async forget(): Promise<ClientForgetResult> {
    const answer = await this.#backend.forget();
    await this.refresh();
    return answer;
  }

  track(eventName: string, attributes: TelemetryAttributes): Promise<boolean> {
    return this.#backend.track(eventName, attributes);
  }

  #publish(status: TelemetryStatus): void {
    this.#snapshot = snapshotOf(status);
    for (const listener of this.#listeners) listener();
  }
}
