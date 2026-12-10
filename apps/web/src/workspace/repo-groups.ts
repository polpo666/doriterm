import type { Space } from "@doriface/ui";

export interface RepoPlace {
  /** The machine and Git common directory together identify a repository. */
  readonly repo: string;
  readonly linked: boolean;
}

export interface GroupedSpace {
  readonly space: Space;
  readonly parent?: string;
  readonly children?: readonly string[];
}

/** Match Herdr: linked checkouts are nested under the first open main checkout. */
export function groupSpaces(spaces: readonly Space[], places: ReadonlyMap<string, RepoPlace>): GroupedSpace[] {
  const firstMain = new Map<string, string>();
  for (const space of spaces) {
    const place = places.get(space.id);
    if (place !== undefined && !place.linked && !firstMain.has(place.repo)) firstMain.set(place.repo, space.id);
  }
  const children = new Map<string, Space[]>();
  for (const space of spaces) {
    const place = places.get(space.id);
    const parent = place?.linked ? firstMain.get(place.repo) : undefined;
    if (parent !== undefined) children.set(parent, [...(children.get(parent) ?? []), space]);
  }
  const rows: GroupedSpace[] = [];
  for (const space of spaces) {
    const place = places.get(space.id);
    if (place?.linked && firstMain.has(place.repo)) continue;
    const nested = children.get(space.id) ?? [];
    rows.push(nested.length === 0 ? { space } : { space, children: nested.map((child) => child.id) });
    for (const child of nested) rows.push({ space: child, parent: space.id });
  }
  return rows;
}

/** Translate a visible row move to an index in the shared, ungrouped layout. */
export function layoutMoveIndex(
  original: readonly Space[],
  visible: readonly Space[],
  id: string,
  to: number,
  grouped = groupSpaces(original, new Map()),
): number | null {
  const from = visible.findIndex((space) => space.id === id);
  const target = visible[to];
  const sourceIndex = original.findIndex((space) => space.id === id);
  if (from < 0 || target === undefined || sourceIndex < 0 || from === to) return null;
  const sourceRow = grouped.find((item) => item.space.id === id);
  const targetRow = grouped.find((item) => item.space.id === target.id);
  if (sourceRow === undefined || targetRow === undefined) return null;
  let anchor = targetRow;
  let after = to > from;
  if (sourceRow.parent !== undefined) {
    if (target.id === sourceRow.parent) after = true;
    else if (targetRow.parent !== sourceRow.parent) return null;
  } else {
    if (targetRow.parent === id) return null;
    const parentId = targetRow.parent ?? (targetRow.children === undefined ? undefined : target.id);
    if (parentId !== undefined) {
      const group = grouped.filter((item) => item.space.id === parentId || item.parent === parentId);
      anchor = (after ? group.at(-1) : group[0]) ?? targetRow;
    }
  }
  const targetIndex = original.findIndex((space) => space.id === anchor.space.id);
  if (targetIndex < 0) return null;
  const afterRemoval = targetIndex - (sourceIndex < targetIndex ? 1 : 0);
  return afterRemoval + (after ? 1 : 0);
}
