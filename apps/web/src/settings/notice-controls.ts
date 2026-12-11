import type { PushView } from "../push/push-settings.ts";

export type NoticeAction = "check-again" | "turn-off" | "turn-on";

/** What Settings > Notifications lets the reader do in one state: its buttons, and whether the rest can be changed. */
export interface NoticeControls {
  readonly actions: readonly NoticeAction[];
  /** Turn on is shown but cannot be pressed. */
  readonly turnOnDisabled: boolean;
  /** Send test, the event switches and the machine switches. */
  readonly editable: boolean;
  /**
   * The button whose work is still running, which is the only one that spins (#1152): one of the actions, or Send test,
   * which waits for the agents' feed to open (#1893).
   */
  readonly running: NoticeAction | "test" | null;
}

export function noticeControls(view: Pick<PushView, "on" | "busy" | "permission">): NoticeControls {
  const blocked = view.permission === "denied";
  const editable = view.on && view.busy === null;
  const running =
    view.busy === "check-again" || view.busy === "turn-on" || view.busy === "turn-off" || view.busy === "test"
      ? view.busy
      : null;
  if (view.on) return { actions: ["turn-off"], turnOnDisabled: false, editable, running };
  return { actions: ["turn-on"], turnOnDisabled: view.busy !== null || blocked, editable, running };
}
