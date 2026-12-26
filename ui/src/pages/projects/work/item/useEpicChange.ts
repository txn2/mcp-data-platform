import { toastWithUndo } from "@/api/changes";
import { changeWorkOf, patchWork, useChangeWork, useWorkRefresh, type Epic, type EpicStatus, type WorkPatch } from "@/api/portal/hooks/work";
import { plural } from "@/lib/values";
import { useSayName } from "../usePeople";
import { whyRefused } from "../workWords";

/** The way back after an epic was closed: it is open again, and has its items again. */
async function reopen(e: Epic, version: number, was: EpicStatus, moved: string[]) {
  await patchWork(e.project, e.id, { status: was, base_version: version });
  if (moved.length > 0) await changeWorkOf(e.project, moved, { epic: e.id });
}

/** Changes of an epic. Each can be taken back, and each rejects with a sentence. */
export function useEpicChange(e: Epic) {
  const change = useChangeWork();
  const refresh = useWorkRefresh();
  const sayName = useSayName();
  const after = () => void refresh(e.project);

  const send = async (patch: WorkPatch) => {
    const view = await change.mutateAsync({ project: e.project, ref: e.id, patch: { ...patch, base_version: e.version } });
    return view.epic!;
  };
  /** A fact: who looks after it, or its day. */
  const save = async (patch: WorkPatch, back: WorkPatch, said: string) => {
    const now = await send(patch).catch((error: unknown) => { throw new Error(whyRefused(error, sayName)); });
    toastWithUndo(said, () => patchWork(e.project, e.id, { ...back, base_version: now.version }), after);
  };
  const setStatus = async (status: EpicStatus, said: string, rest: WorkPatch = {}) => {
    const now = await send({ status, ...rest });
    const moved = now.moved ?? [];
    toastWithUndo(moved.length > 0 ? `${plural(moved.length, "item")} moved, and the epic is closed` : said, () => reopen(e, now.version, e.status, moved), after);
  };
  return { busy: change.isPending, save, setStatus, why: (error: unknown) => whyRefused(error, sayName), after };
}
