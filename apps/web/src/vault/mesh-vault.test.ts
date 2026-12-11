import { describe, expect, test } from "bun:test";
import type { JsonValue } from "@doriface/protocol";
import { contextOf, testDevice } from "../../../../packages/vault/src/testing.ts";
import { memoryStore } from "../storage/idb.ts";
import { MeshVault, type MeshVaultDeps } from "./mesh-vault.ts";
import type { VaultReplica } from "./vault-sync.ts";

function machine(): VaultReplica {
  let held: { value: JsonValue; version: number } = { value: null, version: 0 };
  return {
    on: null,
    get: async () => held,
    set: async (value, version) => {
      if (version !== held.version) throw new Error("stale");
      held = { value, version: version + 1 };
      return { version: held.version };
    },
  };
}

async function device(replica: VaultReplica, members: () => readonly string[]) {
  const me = await testDevice();
  const base = contextOf(me, []);
  const deps: MeshVaultDeps = {
    scope: async () => ({
      member: { mesh: base.mesh, members: new Set(members()), removed: new Set<string>(), self: me.signer },
      replicas: async () => [replica],
    }),
    key: async () => me.key,
    storage: memoryStore(),
    now: base.now,
  };
  return { me, vault: new MeshVault(deps) };
}

describe("mesh vault", () => {
  test("with no connection the vault says it needs a machine, member or not (#3069)", async () => {
    const signPubs: string[] = [];
    const member = await device(machine(), () => signPubs);
    signPubs.push(member.me.signPub);
    member.vault.offline();
    expect(member.vault.snapshot.phase).toBe("offline");
    const outsider = await device(machine(), () => []);
    outsider.vault.offline();
    expect(outsider.vault.snapshot.phase).toBe("offline");
  });

  test("a connected device outside the mesh cannot use the vault and reads as joining, not as asked to join (#3069)", async () => {
    const outsider = await device(machine(), () => []);
    await outsider.vault.sync();
    expect(outsider.vault.snapshot.phase).toBe("joining");
  });
});
