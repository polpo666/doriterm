import type { HcConnection } from "@doriface/client";
import { parseWorktrees } from "@doriface/protocol";
import { useEffect, useMemo, useState } from "react";
import { pollWhileVisible } from "../connection/poll-while-visible.ts";
import type { ListedSpace } from "./model.ts";
import type { RepoPlace } from "./repo-groups.ts";

interface Query {
  readonly key: string;
  readonly on: string | null;
  readonly dir: string;
}

interface PlaceRead {
  readonly top: string;
  readonly common: string;
  readonly main: string | null;
}

const GIT_SCRIPT = `f=$1; case "$f" in "~/"*) f="$HOME/\${f#"~/"}";; esac
cd -- "$f" 2>/dev/null || exit 3
top=$(LC_ALL=C git --no-optional-locks rev-parse --path-format=absolute --show-toplevel) || exit 5
common=$(LC_ALL=C git --no-optional-locks rev-parse --path-format=absolute --git-common-dir) || exit 5
printf '%s\\0%s\\0' "$top" "$common"
git --no-optional-locks worktree list --porcelain -z`;

const decode = (base64: string): string =>
  new TextDecoder().decode(Uint8Array.from(atob(base64), (char) => char.charCodeAt(0)));

async function readPlace(connection: HcConnection, query: Query): Promise<PlaceRead | null | undefined> {
  try {
    const result = await connection.call("machine.exec", {
      argv: ["sh", "-c", GIT_SCRIPT, "sh", query.dir],
      ...(query.on === null ? {} : { on: query.on }),
      timeout: 15,
    });
    if (result.truncated === true || result.timed_out === true) return undefined;
    if (result.code === 5 && decode(result.stderr).includes("not a git repository")) return null;
    if (result.code !== 0) return undefined;
    const text = decode(result.stdout);
    const [top, common, ...records] = text.split("\0");
    const main = parseWorktrees(`\0${records.join("\0")}`).trees.find((tree) => tree.main)?.folder ?? null;
    return top && common ? { top, common, main } : undefined;
  } catch {
    return undefined;
  }
}

/** Read at most six Git processes at once and keep the last answer during transient failures. */
export function useRepoPlaces(
  connection: HcConnection,
  spaces: readonly ListedSpace[],
): ReadonlyMap<string, RepoPlace> {
  // layoutSpaces resolves the saved Space folder first and only falls back to a terminal cwd.
  const requested = spaces.map((space) => {
    const dir = space.dir;
    const on = space.machine ?? null;
    return { id: space.id, key: JSON.stringify([on, dir]), on, dir };
  });
  const signature = JSON.stringify(requested);
  const [answers, setAnswers] = useState<ReadonlyMap<string, PlaceRead>>(new Map());
  useEffect(() => {
    const all: readonly (Query & { readonly id: string })[] = JSON.parse(signature);
    const queries = [...new Map(all.filter((query) => query.dir !== "").map((query) => [query.key, query])).values()];
    let live = true;
    let busy = false;
    const read = async (): Promise<void> => {
      if (busy) return;
      busy = true;
      let next = 0;
      const results = new Map<string, PlaceRead | null>();
      const worker = async (): Promise<void> => {
        const query = queries[next++];
        if (query === undefined) return;
        const place = await readPlace(connection, query);
        if (place !== undefined) results.set(query.key, place);
        await worker();
      };
      await Promise.all(Array.from({ length: Math.min(6, queries.length) }, worker));
      busy = false;
      if (!live) return;
      setAnswers((before) => {
        const kept = new Map<string, PlaceRead>();
        for (const query of queries) {
          const result = results.has(query.key) ? results.get(query.key) : before.get(query.key);
          if (result !== undefined && result !== null) kept.set(query.key, result);
        }
        return JSON.stringify([...before]) === JSON.stringify([...kept]) ? before : kept;
      });
    };
    const stop = pollWhileVisible(() => void read(), 60_000);
    return () => {
      live = false;
      stop();
    };
  }, [connection, signature]);
  return useMemo(() => {
    const places = new Map<string, RepoPlace>();
    for (const query of requested) {
      const answer = answers.get(query.key);
      if (answer !== undefined)
        places.set(query.id, {
          repo: JSON.stringify([query.on, answer.common]),
          linked: answer.common !== `${answer.top}/.git`,
          main: answer.main,
        });
    }
    return places;
  }, [answers, signature]);
}
