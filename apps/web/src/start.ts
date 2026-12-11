import { loadRelayDeployment } from "./deployment/relay-config.ts";

async function start(): Promise<void> {
  await loadRelayDeployment();
  await import("./main.tsx");
}

void start();
