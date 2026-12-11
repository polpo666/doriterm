import { describe, expect, test } from "bun:test";
import { noticeControls } from "./notice-controls.ts";

describe("Settings > Notifications controls", () => {
  test("off, on, and busy keep the controls they had", () => {
    expect(noticeControls({ on: false, busy: null, permission: null })).toEqual({
      actions: ["turn-on"],
      turnOnDisabled: false,
      editable: false,
      running: null,
    });
    expect(noticeControls({ on: true, busy: null, permission: "granted" })).toEqual({
      actions: ["turn-off"],
      turnOnDisabled: false,
      editable: true,
      running: null,
    });
    expect(noticeControls({ on: true, busy: "check-again", permission: null }).editable).toBe(false);
    expect(noticeControls({ on: false, busy: null, permission: "denied" })).toEqual({
      actions: ["turn-on"],
      turnOnDisabled: true,
      editable: false,
      running: null,
    });
  });

  test("only the action whose work is still running spins, not every action on the row (#1152)", () => {
    expect(noticeControls({ on: true, busy: "turn-off", permission: "denied" }).running).toBe("turn-off");
    // Send test started the test it waits on, so its button spins (#1893); a save or a move belongs to no button.
    expect(noticeControls({ on: true, busy: "test", permission: "granted" }).running).toBe("test");
    expect(noticeControls({ on: true, busy: "save", permission: "granted" }).running).toBeNull();
    expect(noticeControls({ on: true, busy: "move", permission: "granted" }).running).toBeNull();
  });
});
