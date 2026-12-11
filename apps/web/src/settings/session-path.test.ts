import { expect, test } from "bun:test";
import { sessionPathLabel, sessionPathWord } from "./session-path.ts";

test("the relay and loopback paths have distinct labels", () => {
  expect(sessionPathWord("relay")).toBe("Relay");
  expect(sessionPathLabel("relay")).toBe("Through the relay");
  expect(sessionPathLabel("loopback")).toBe("On this computer");
});
