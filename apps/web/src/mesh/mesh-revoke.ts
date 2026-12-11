/** One machine or browser a revoke names. */
export interface RevokeRef {
  readonly hostId: string;
  readonly name: string;
}

/** The host's plan (`written: false`) or the revoke it wrote; or why it did not happen, in words to show. */
export type RevokeAnswer =
  | { readonly written: boolean; readonly subjects: readonly RevokeRef[]; readonly clients: readonly RevokeRef[] }
  | { readonly refused: string };

export type MeshRevoke = (member: string, expect?: readonly string[]) => Promise<RevokeAnswer>;

const refsOf = (value: unknown): readonly RevokeRef[] | undefined => {
  if (!Array.isArray(value)) return undefined;
  const refs = value.flatMap((entry: unknown) => {
    const hostId = typeof entry === "object" && entry !== null ? Reflect.get(entry, "hostId") : undefined;
    const name = typeof entry === "object" && entry !== null ? Reflect.get(entry, "name") : undefined;
    return typeof hostId === "string" && typeof name === "string" ? [{ hostId, name }] : [];
  });
  return refs.length === value.length ? refs : undefined;
};

/** The host's reply to a mesh revoke. */
export function revokeAnswerOf(value: unknown): RevokeAnswer {
  const field = (key: string): unknown =>
    typeof value === "object" && value !== null ? Reflect.get(value, key) : undefined;
  const written = field("written");
  const subjects = refsOf(field("subjects"));
  const clients = refsOf(field("clients") ?? []);
  if (typeof written === "boolean" && subjects !== undefined && clients !== undefined)
    return { written, subjects, clients };
  const reason = field("reason");
  return { refused: typeof reason === "string" ? reason : "The host returned no disconnect result." };
}
