import type { ConnectionPath } from "../connection/connect.ts";

export function sessionPathWord(path: ConnectionPath): string {
  return path === "loopback" ? "Loopback" : "Relay";
}

export function sessionPathLabel(path: ConnectionPath): string {
  return path === "loopback" ? "On this computer" : "Through the relay";
}
