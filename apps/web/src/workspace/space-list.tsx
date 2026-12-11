import { RowDropCaret, RowDropIndicator, type Space, cn, rowPlacement, useListDrag } from "@doriface/ui";
import { Fragment, type KeyboardEvent, type MouseEvent, type ReactNode, useMemo, useRef, useState } from "react";
import { ChevronDown, ChevronRight, FolderGit2 } from "lucide-react";
import { resolveKeymap } from "../keys/keymap.ts";
import { useOverrides } from "../keys/keymap-store.ts";
import { currentPlatform } from "../keys/trigger.ts";
import { reorderKeys, reorderStep } from "./reorder-keys.ts";
import { spaceDropOf, useSpaceDrag } from "./space-drop.tsx";
import { groupSpaces, layoutMoveIndex, type RepoPlace } from "./repo-groups.ts";
import { useRepoFolds } from "./repo-folds.ts";

/** What a space row needs to move: present only when its machine's list holds more than one space it may reorder. */
export interface SpaceReorder {
  readonly index: number;
  readonly count: number;
  /** Moves this space to index `to`, by its menu, its keys or a drop. */
  readonly move: (to: number) => void;
  /** Each direction's first chord, for the menu's chips; undefined when nothing is bound to it. */
  readonly keys: { readonly up: readonly string[] | undefined; readonly down: readonly string[] | undefined };
  /** The move keys, on the element the row's button is focused in. */
  readonly onKeyDown: (event: KeyboardEvent<HTMLElement>) => void;
}

export interface SpaceListProps {
  readonly spaces: readonly Space[];
  /** Moves space `id` to index `to`; undefined leaves the rows still (one space, the icon rail, or no layout to write). */
  readonly move: ((id: string, to: number) => void) | undefined;
  readonly onDoubleClick: ((space: Space) => void) | undefined;
  readonly className?: string;
  readonly repoPlaces?: ReadonlyMap<string, RepoPlace>;
  readonly rail?: boolean;
  readonly filtering?: boolean;
  readonly row: (space: Space, reorder: SpaceReorder | undefined) => ReactNode;
}

const STILL = { offset: 0, className: "" } as const;

/**
 * Whether a release at this point keeps the row in `list`. Another machine's space rows refuse it, as herdr refuses a
 * space dragged onto another machine's row; a point over anything else (a header, a notice, a terminal) leaves the
 * landing where the drag put it.
 */
function staysIn(list: HTMLElement | null, clientX: number, clientY: number): boolean {
  if (list === null) return true;
  for (const other of document.querySelectorAll("[data-space-list]")) {
    if (other === list) continue;
    const box = other.getBoundingClientRect();
    if (clientX >= box.left && clientX <= box.right && clientY >= box.top && clientY <= box.bottom) return false;
  }
  return true;
}

/**
 * One machine's spaces as a list whose rows drag into a new order, each row's menu and keys moving it too. The order the
 * drop writes is the machine's layout document, so every device reads it; a drop the list does not take changes nothing.
 */
export function SpaceList({
  spaces,
  move,
  onDoubleClick,
  className,
  row,
  repoPlaces,
  rail = false,
  filtering = false,
}: SpaceListProps) {
  const list = useRef<HTMLDivElement | null>(null);
  const [folded, toggleFold] = useRepoFolds();
  const groups = groupSpaces(spaces, repoPlaces ?? new Map());
  const isVisible = (item: (typeof groups)[number]) =>
    rail || filtering || item.parent === undefined || !folded.includes(item.parent);
  const visible = groups.filter(isVisible);
  const entries = groups.filter((item) => isVisible(item) || (!rail && item.repository !== undefined));
  const rows = visible.map((item) => item.space);
  const [said, setSaid] = useState("");
  const overrides = useOverrides();
  const keymap = useMemo(() => resolveKeymap(currentPlatform(), overrides), [overrides]);
  const chips = reorderKeys(currentPlatform(), keymap);
  const onMove = move === undefined || rows.length < 2 ? undefined : move;
  const tabDrag = useSpaceDrag().state;
  const moveTo = (space: Space, to: number): void => {
    if (onMove === undefined) return;
    const position = layoutMoveIndex(spaces, rows, space.id, to, groups);
    if (position === null) return;
    onMove(space.id, position);
    setSaid(`Moved ${space.name} to position ${to + 1} of ${rows.length}`);
  };
  const { drag, settle, onPointerDown, onClickCapture } = useListDrag(
    list,
    rows.map((space) => space.id),
    {
      onMove: (id, to) => {
        const space = rows.find((each) => each.id === id);
        if (space !== undefined) moveTo(space, to);
      },
      canDrop: ({ clientX, clientY }) => staysIn(list.current, clientX, clientY),
    },
  );
  const siblingsOf = (space: Space): readonly Space[] => {
    const current = visible.find((item) => item.space.id === space.id);
    return current === undefined
      ? []
      : visible.filter((item) => item.parent === current.parent).map((item) => item.space);
  };
  const moveSibling = (space: Space, to: number): void => {
    const target = siblingsOf(space)[to];
    if (target === undefined) return;
    moveTo(
      space,
      rows.findIndex((item) => item.id === target.id),
    );
  };
  const onKeyMove = (event: KeyboardEvent<HTMLElement>, space: Space): void => {
    if (onMove === undefined) return;
    const step = reorderStep(event, currentPlatform(), keymap);
    if (step === null) return;
    const siblings = siblingsOf(space);
    const to = siblings.findIndex((item) => item.id === space.id) + step;
    if (siblings[to] === undefined) return;
    event.preventDefault();
    event.stopPropagation();
    moveSibling(space, to);
  };
  const reorderOf = (space: Space): SpaceReorder | undefined => {
    const siblings = siblingsOf(space);
    return onMove === undefined || siblings.length < 2
      ? undefined
      : {
          index: siblings.findIndex((item) => item.id === space.id),
          count: siblings.length,
          move: (to) => moveSibling(space, to),
          keys: chips,
          onKeyDown: (event) => onKeyMove(event, space),
        };
  };
  return (
    <div ref={list} data-space-list className={cn("relative flex flex-col gap-px", className)}>
      {drag === null ? null : <RowDropIndicator drag={drag} />}
      {drag === null ? null : <RowDropCaret drag={drag} />}
      {/* role="status" is already polite: the move is read out once, as the Machines list's own move is. */}
      {onMove === undefined ? null : (
        <span role="status" className="sr-only">
          {said}
        </span>
      )}
      {entries.map((item) => {
        const { space, parent, children, repository } = item;
        const index = rows.findIndex((candidate) => candidate.id === space.id);
        const place = onMove === undefined ? STILL : rowPlacement(space.id, index, drag, settle);
        // A tab dragged out of the strip: a space it cannot move to dims as a whole and shows no wash, so nothing on it
        // reads as a target; the space under the pointer says what a drop does there (space-drop.tsx).
        const { mark, note, over } = spaceDropOf(tabDrag, space.id);
        return (
          <Fragment key={space.id}>
            {rail || repository === undefined ? null : (
              <button
                type="button"
                data-repo-heading
                title={repository.folder}
                aria-label={`${!filtering && folded.includes(repository.id) ? "Expand" : "Collapse"} ${repository.name} worktrees`}
                aria-expanded={filtering || !folded.includes(repository.id)}
                disabled={filtering}
                onClick={() => toggleFold(repository.id)}
                className="flex h-(--row) min-w-0 items-center gap-2 rounded-md px-1 text-left text-sm text-foreground hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring"
              >
                {!filtering && folded.includes(repository.id) ? (
                  <ChevronRight aria-hidden className="size-3.5" />
                ) : (
                  <ChevronDown aria-hidden className="size-3.5" />
                )}
                <FolderGit2 aria-hidden className="size-4 shrink-0 text-muted-foreground" />
                <span className="truncate">{repository.name}</span>
              </button>
            )}
            {index < 0 ? null : (
              <div
                data-space-row
                data-space-key={space.id}
                data-space-name={space.name}
                {...(mark === undefined ? {} : { "data-space-drop": mark })}
                {...(onMove === undefined ? {} : { "data-drag-id": space.id })}
                {...(drag?.id === space.id ? { "data-dragging": "" } : {})}
                style={place.offset === 0 ? undefined : { translate: `0 ${place.offset}px` }}
                className={cn("relative", place.className)}
                {...(onMove === undefined
                  ? {}
                  : { onPointerDown: (event) => onPointerDown(event, space.id, index), onClickCapture })}
                {...(onDoubleClick === undefined
                  ? {}
                  : {
                      onDoubleClick: (event: MouseEvent) => {
                        if (!(event.target instanceof Element) || event.target.closest("[data-drag-ignore]") === null)
                          onDoubleClick(space);
                      },
                    })}
              >
                {!rail && children !== undefined ? (
                  <button
                    type="button"
                    data-drag-ignore
                    aria-label={`${!filtering && folded.includes(space.id) ? "Expand" : "Collapse"} ${space.name} worktrees`}
                    aria-expanded={filtering || !folded.includes(space.id)}
                    disabled={filtering}
                    onClick={() => toggleFold(space.id)}
                    className="absolute left-1 top-0 z-10 flex h-(--row) w-5 items-center justify-center rounded text-muted-foreground hover:text-foreground"
                  >
                    {!filtering && folded.includes(space.id) ? (
                      <ChevronRight aria-hidden className="size-3.5" />
                    ) : (
                      <ChevronDown aria-hidden className="size-3.5" />
                    )}
                  </button>
                ) : null}
                <div
                  data-space-dim={mark === "refused" ? "" : undefined}
                  className={cn(
                    "transition-opacity duration-(--duration-color)",
                    !rail && parent !== undefined && "pl-8",
                    !rail && children !== undefined && "pl-5",
                    mark === "refused" && "opacity-40 [&_*]:bg-transparent!",
                  )}
                >
                  {row(space, reorderOf(space))}
                </div>
                {note}
                {over}
              </div>
            )}
          </Fragment>
        );
      })}
    </div>
  );
}
