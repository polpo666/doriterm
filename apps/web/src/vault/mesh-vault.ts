import {
  holderMemory,
  strangerMemory,
  type Keyholder,
  type KeyProtection,
  maintain,
  openersOf,
  type MemberSigner,
  resolveVault,
  type VaultContext,
  type VaultDoc,
} from "@doriface/vault";
import { RevisionLedger } from "typevault/core";
import type { KeyValueStore } from "../storage/idb.ts";
import { syncVault, type VaultReplica } from "./vault-sync.ts";

export interface MeshMember {
  readonly mesh: string;
  /** signPubs of the current members, from this device's verified mesh records. */
  readonly members: ReadonlySet<string>;
  /** signPubs those records revoke. */
  readonly removed: ReadonlySet<string>;
  readonly self: MemberSigner;
}

/**
 * One membership's vault, taken from one selection: the key that signs for it and the machines that hold its copies
 * (review of #2890). Read separately, the two could name different meshes, and one mesh's signature would reach the other.
 */
export interface VaultScope {
  readonly member: MeshMember;
  readonly replicas: () => Promise<readonly VaultReplica[]>;
}

export interface MeshVaultDeps {
  /** This device's place in the selected machine's mesh, or undefined when it has none there. */
  readonly scope: () => Promise<VaultScope | undefined>;
  readonly key: () => Promise<Keyholder>;
  readonly storage: KeyValueStore;
  readonly now: () => string;
}

export interface VaultMember {
  readonly signPub: string;
  readonly protection: KeyProtection;
  readonly self: boolean;
  readonly opens: boolean;
}

export interface MeshVaultSnapshot {
  /** `joining`: connected, while this device is not (yet) in the selected machine's mesh (`admission.ts` says why). */
  readonly phase: "loading" | "joining" | "offline" | "ready" | "failed";
  readonly message?: string;
  readonly members: readonly VaultMember[];
  readonly protection: KeyProtection | undefined;
}

const LEDGER = "vault-ledger";
const HOLDERS = "vault-holders";
const STRANGERS = "vault-strangers";
const INITIAL: MeshVaultSnapshot = { phase: "loading", members: [], protection: undefined };

function ledgerOf(value: unknown): Record<string, number> {
  if (typeof value !== "object" || value === null) return {};
  return Object.fromEntries(
    Object.entries(value).filter((pair): pair is [string, number] => Number.isSafeInteger(pair[1])),
  );
}

function stringsOf(value: unknown): Record<string, string> {
  if (typeof value !== "object" || value === null) return {};
  return Object.fromEntries(
    Object.entries(value).filter((pair): pair is [string, string] => typeof pair[1] === "string"),
  );
}

function holdersOf(value: unknown): Record<string, string[]> {
  if (typeof value !== "object" || value === null) return {};
  return Object.fromEntries(
    Object.entries(value).flatMap(([tier, holders]) =>
      Array.isArray(holders) ? [[tier, holders.filter((holder): holder is string => typeof holder === "string")]] : [],
    ),
  );
}

/**
 * This device's view of the mesh vault: syncs the `doriface-vault` document with every reachable machine, keeps the
 * vault by announcing this device, wrapping new members, and rotating after a removal.
 */
export class MeshVault {
  readonly #deps: MeshVaultDeps;
  readonly #listeners = new Set<() => void>();
  #snapshot: MeshVaultSnapshot = INITIAL;
  #ledger: RevisionLedger | undefined;
  #memory: ReturnType<typeof holderMemory> | undefined;
  #strangers: ReturnType<typeof strangerMemory> | undefined;

  constructor(deps: MeshVaultDeps) {
    this.#deps = deps;
  }

  get snapshot(): MeshVaultSnapshot {
    return this.#snapshot;
  }

  subscribe = (listener: () => void): (() => void) => {
    this.#listeners.add(listener);
    return () => this.#listeners.delete(listener);
  };

  sync(): Promise<void> {
    return this.#round();
  }

  /**
   * With no connection the vault needs a machine, member or not: a paired device becomes a member on its next
   * connection (#3069), so it is never told to join a mesh.
   */
  offline(): void {
    this.#set({ ...INITIAL, phase: "offline" });
  }

  async #context(): Promise<{ readonly ctx: VaultContext; readonly scope: VaultScope } | undefined> {
    const scope = await this.#deps.scope();
    const member = scope?.member;
    if (scope === undefined || member === undefined || !member.members.has(member.self.signPub)) return undefined;
    this.#ledger ??= new RevisionLedger(ledgerOf(await this.#deps.storage.get(LEDGER)));
    this.#memory ??= holderMemory(holdersOf(await this.#deps.storage.get(HOLDERS)));
    this.#strangers ??= strangerMemory(stringsOf(await this.#deps.storage.get(STRANGERS)));
    const ctx = {
      ...member,
      key: await this.#deps.key(),
      ledger: this.#ledger,
      memory: this.#memory,
      strangers: this.#strangers,
      now: this.#deps.now,
    };
    return { ctx, scope };
  }

  async #round(): Promise<void> {
    try {
      const scoped = await this.#context();
      if (scoped === undefined) return this.#set({ ...INITIAL, phase: "joining" });
      const { ctx, scope } = scoped;
      const { doc } = await syncVault(await scope.replicas(), (merged) => maintain(merged, ctx), ctx.mesh);
      if (this.#ledger?.dirty === true) {
        await this.#deps.storage.put(LEDGER, this.#ledger.snapshot());
        this.#ledger.saved();
      }
      if (this.#memory !== undefined) await this.#deps.storage.put(HOLDERS, this.#memory.snapshot());
      if (this.#strangers !== undefined) await this.#deps.storage.put(STRANGERS, this.#strangers.snapshot());
      this.#set(this.#view(doc, ctx));
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : String(cause);
      this.#set({ ...this.#snapshot, phase: "failed", message });
    }
  }

  #view(doc: VaultDoc, ctx: VaultContext): MeshVaultSnapshot {
    const resolved = resolveVault(doc, ctx);
    const { devices } = resolved;
    const holders = openersOf(doc, ctx, resolved);
    const members = [...devices.values()].map((device) => ({
      signPub: device.signPub,
      protection: device.protection,
      self: device.signPub === ctx.self.signPub,
      opens: holders.has(device.signPub),
    }));
    return { phase: "ready", members, protection: ctx.key.protection };
  }

  #set(next: MeshVaultSnapshot): void {
    this.#snapshot = next;
    for (const listener of this.#listeners) listener();
  }
}
