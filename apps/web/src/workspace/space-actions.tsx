import { IconButton, Menu, MenuItem, type Space } from "@doriface/ui";
import { ArrowDown, ArrowUp, Ellipsis, GitBranchPlus, Pencil, Trash2, X } from "lucide-react";
import { useSpaceClosing } from "./space-close-context.ts";
import { useSpaceRenaming } from "./space-rename-context.ts";
import type { SpaceReorder } from "./space-list.tsx";
import { useSpaceWorktrees } from "./space-worktrees.tsx";

/**
 * A space row's "..." menu: Rename space asks for the new name; Close space asks before it ends the space's tabs. Move
 * up and Move down are the list's single-pointer path (WCAG 2.5.7), with the move keys the rows themselves take.
 */
export function SpaceActions({
  space,
  reorder,
}: {
  readonly space: Space;
  readonly reorder: SpaceReorder | undefined;
}) {
  return (
    <Menu align="end" trigger={<IconButton label={`More for ${space.name}`} icon={<Ellipsis />} className="size-6" />}>
      <SpaceMenuItems space={space} reorder={reorder} />
    </Menu>
  );
}

/**
 * What can be done with a space: its "..." menu and its right-click menu hold the same items, on a phone its list row's
 * "..." and the space screen's own "..." too.
 */
export function SpaceMenuItems({
  space,
  reorder,
}: {
  readonly space: Pick<Space, "id">;
  readonly reorder: SpaceReorder | undefined;
}) {
  const renaming = useSpaceRenaming();
  const closing = useSpaceClosing();
  const worktrees = useSpaceWorktrees();
  return (
    <>
      <MenuItem icon={<Pencil />} disabled={renaming.refusal(space.id) !== null} onClick={() => renaming.ask(space.id)}>
        Rename space…
      </MenuItem>
      {worktrees.place(space.id) === undefined ? null : (
        <MenuItem icon={<GitBranchPlus />} onClick={() => worktrees.ask("new", space.id)}>
          New worktree…
        </MenuItem>
      )}
      {worktrees.place(space.id)?.linked !== true ? null : (
        <MenuItem icon={<Trash2 />} destructive onClick={() => worktrees.ask("remove", space.id)}>
          Remove worktree…
        </MenuItem>
      )}
      {reorder === undefined ? null : (
        <>
          <MenuItem
            icon={<ArrowUp />}
            disabled={reorder.index === 0}
            {...(reorder.keys.up === undefined ? {} : { keys: reorder.keys.up })}
            onClick={() => reorder.move(reorder.index - 1)}
          >
            Move up
          </MenuItem>
          <MenuItem
            icon={<ArrowDown />}
            disabled={reorder.index === reorder.count - 1}
            {...(reorder.keys.down === undefined ? {} : { keys: reorder.keys.down })}
            onClick={() => reorder.move(reorder.index + 1)}
          >
            Move down
          </MenuItem>
        </>
      )}
      <MenuItem
        icon={<X />}
        destructive
        disabled={closing.refusal(space.id) !== null}
        onClick={() => closing.ask(space.id)}
      >
        Close space…
      </MenuItem>
    </>
  );
}
