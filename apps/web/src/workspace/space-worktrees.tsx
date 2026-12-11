import type { HcConnection } from "@doriface/client";
import { parseWorktrees, worktreesArgv, type Terminal, type WorktreeList } from "@doriface/protocol";
import { Button, Dialog, Input } from "@doriface/ui";
import { createContext, useContext, useRef, useState, type ReactNode } from "react";
import { run } from "../changes/read-changes.ts";
import { trackFeatureUsed } from "../telemetry/track.ts";
import { addWorktree, removeWorktree } from "../worktrees/use-worktrees.ts";
import type { ListedSpace } from "./model.ts";
import type { RepoPlace } from "./repo-groups.ts";
import { sessionCalls } from "./session-actions.ts";
import { closeSpace, type SpaceCloseDrops } from "./space-close.ts";
import { useSpaceSelection } from "./space-selection.ts";
import type { MachineLayout } from "./use-layout-docs.ts";
import { useMachinesContext } from "./use-machines.ts";

type Action = { readonly kind: "new" | "remove"; readonly space: ListedSpace };
interface SpaceWorktreesActions {
  readonly place: (id: string) => RepoPlace | undefined;
  readonly ask: (kind: Action["kind"], id: string) => void;
}
const Context = createContext<SpaceWorktreesActions>({ place: () => undefined, ask: () => {} });
export const useSpaceWorktrees = () => useContext(Context);

const expand = (path: string, home: string) =>
  path === "~" ? home : path.startsWith("~/") ? `${home}${path.slice(1)}` : path;
const inside = (dir: string, root: string) => dir === root || dir.startsWith(`${root}/`);

/** Find the deepest checkout containing the saved space folder, including a checkout nested inside another. */
function checkout(list: WorktreeList, folder: string) {
  const dir = expand(folder, list.home).replace(/\/+$/, "") || "/";
  return list.trees.filter((tree) => inside(dir, tree.folder)).toSorted((a, b) => b.folder.length - a.folder.length)[0];
}

export function SpaceWorktrees({
  connection,
  terminals,
  layouts,
  spaces,
  drops,
  children,
}: {
  readonly connection: HcConnection;
  readonly terminals: readonly Terminal[];
  readonly layouts: readonly MachineLayout[];
  readonly spaces: readonly ListedSpace[];
  readonly drops: SpaceCloseDrops;
  readonly children: ReactNode;
}) {
  const { repoPlaces } = useSpaceSelection();
  const machines = useMachinesContext();
  const [action, setAction] = useState<Action | null>(null);
  const latest = useRef({ terminals, layouts, spaces, drops });
  latest.current = { terminals, layouts, spaces, drops };
  const space = action?.space;
  return (
    <Context
      value={{
        place: (id) => repoPlaces?.get(id),
        ask: (kind, id) => {
          const target = spaces.find((item) => item.id === id);
          if (target !== undefined) setAction({ kind, space: target });
        },
      }}
    >
      {children}
      {action === null || space === undefined ? null : (
        <WorktreeDialog
          key={`${action.kind}:${space.id}`}
          action={action}
          space={space}
          onClose={() => setAction(null)}
          onCreate={async (branch) => {
            const on = space.machine ?? null;
            const result = await addWorktree(connection, space.dir, branch, on);
            if (result.kind === "refused") return result.reason;
            trackFeatureUsed("worktree_create");
            machines.start({ cwd: result.value, ...(on === null ? {} : { on }) });
            return null;
          }}
          onRemove={async () => {
            const on = space.machine ?? null;
            try {
              const read = await run(connection, worktreesArgv(space.dir), on);
              if (read.kind === "refused") return read.reason;
              const list = parseWorktrees(read.value);
              const tree = checkout(list, space.dir);
              if (tree === undefined || tree.main || tree.locked || tree.prunable)
                return "This is not an available linked worktree.";
              const others = latest.current.spaces.filter(
                (item) =>
                  item.id !== space.id &&
                  (item.machine ?? null) === on &&
                  checkout(list, item.dir)?.folder === tree.folder,
              );
              if (others.length > 0) return "Another space is using this worktree. Close it first.";
              const status = await run(
                connection,
                ["git", "-C", tree.folder, "status", "--porcelain", "--untracked-files=all"],
                on,
              );
              if (status.kind === "refused") return status.reason;
              if (status.value !== "") return "This worktree has uncommitted changes. Keep or remove them first.";
              const main = list.trees.find((item) => item.main);
              if (main === undefined) return "The main checkout is unavailable.";
              const now = latest.current;
              await closeSpace(sessionCalls(connection), now.layouts, now.spaces, now.terminals, space.id, now.drops);
              const removed = await removeWorktree(connection, main.folder, tree.folder, on);
              return removed.kind === "read"
                ? null
                : `The space was closed, but Git could not remove the worktree: ${removed.reason}`;
            } catch (error) {
              return error instanceof Error ? error.message : String(error);
            }
          }}
        />
      )}
    </Context>
  );
}

function WorktreeDialog({
  action,
  space,
  onClose,
  onCreate,
  onRemove,
}: {
  readonly action: Action;
  readonly space: ListedSpace;
  readonly onClose: () => void;
  readonly onCreate: (branch: string) => Promise<string | null>;
  readonly onRemove: () => Promise<string | null>;
}) {
  const [branch, setBranch] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const submit = async () => {
    if (busy || (action.kind === "new" && branch.trim() === "")) return;
    setBusy(true);
    setError(null);
    const result = action.kind === "new" ? await onCreate(branch.trim()) : await onRemove();
    setBusy(false);
    if (result === null) onClose();
    else setError(result);
  };
  const creating = action.kind === "new";
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) onClose();
      }}
      title={creating ? `New worktree of ${space.name}` : `Remove worktree ${space.name}?`}
      description={
        creating
          ? "An existing local branch is checked out; a new branch starts from this checkout. The worktree is stored under ~/.herdr/worktrees/."
          : "Closes this space and its terminals, then deletes the worktree folder, including ignored files. The branch and its commits stay."
      }
    >
      <form
        onSubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
        className="flex flex-col gap-5"
      >
        {creating ? (
          <Input aria-label="Branch name" placeholder="Branch name" value={branch} onValueChange={setBranch} />
        ) : null}
        {error === null ? null : (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        )}
        <div className="flex justify-end gap-2">
          <Button variant="ghost" type="button" disabled={busy} onClick={onClose}>
            Cancel
          </Button>
          <Button
            variant={creating ? "primary" : "destructive"}
            type="submit"
            loading={busy}
            disabled={creating && branch.trim() === ""}
          >
            {creating ? "Create" : "Remove"}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
