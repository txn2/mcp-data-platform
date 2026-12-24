import { useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { apiFetchRaw, ApiError } from "@/api/portal/client";
import { useLinkToProject, type ProjectKind } from "@/api/portal/hooks/projects";
import { toast } from "@/lib/toast";
import { rememberProjects, type Change } from "./projectChange";

/** Which items each project has, by its id. */
export type Holds = ReadonlyMap<string, ReadonlySet<string>>;

interface Step {
  project: string;
  item: string;
  on: boolean;
}

/** useUnlinkFromProject takes an item out of the project each call names. */
function useUnlinkFromProject(kind: ProjectKind) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ project, item }: { project: string; item: string }) => {
      const res = await apiFetchRaw(`/projects/${encodeURIComponent(project)}/links?kind=${kind}&item=${encodeURIComponent(item)}`, { method: "DELETE" });
      if (res.ok) return;
      const body = (await res.json().catch(() => ({}))) as { detail?: string };
      throw new ApiError(res.status, body.detail || res.statusText, body);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ["projects"] }),
  });
}

/** Why a change to one project did not work: what is still true, then the server's reason. */
function sayRefused(on: boolean, missed: number, of: number, e: unknown): string {
  const what = of === 1 ? "It" : missed === of ? "They" : `${missed} of ${of}`;
  const why = e instanceof Error && e.message ? ` ${e.message.charAt(0).toUpperCase()}${e.message.slice(1)}` : "";
  return `${what} could not be ${on ? "added" : "taken out"}.${why}${/[.!?]$|^$/.test(why) ? "" : "."}`;
}

/**
 * useProjectSave makes the changes one project after another (#3296), says how
 * far it is, and can be stopped after the one in progress. What did not work
 * stays asked for, with its reason, so that trying again does only that.
 */
export function useProjectSave(kind: ProjectKind, items: { id: string }[], read: Holds) {
  const link = useLinkToProject();
  const unlink = useUnlinkFromProject(kind);
  // What was done here, over what was read before it.
  const [done, setDone] = useState<Step[]>([]);
  const [run, setRun] = useState<{ at: number; total: number; stopping: boolean } | null>(null);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [ended, setEnded] = useState({ saved: 0, stopped: false });
  const stop = useRef(false);

  const holds = new Map([...read].map(([id, has]) => [id, new Set(has)]));
  for (const { project, item, on } of done) {
    const has = holds.get(project) ?? new Set<string>();
    if (on) has.add(item);
    else has.delete(item);
    holds.set(project, has);
  }

  const send = ({ project, item, on }: Step) => (on ? link.mutateAsync({ project, kind, item }) : unlink.mutateAsync({ project, item }));

  /** One project's items, each on its own: one that is refused does not keep the others out. */
  async function change({ id, on }: Change, made: Step[]): Promise<string> {
    const todo = items.filter((i) => (holds.get(id)?.has(i.id) ?? false) !== on);
    let missed = 0;
    let why: unknown;
    for (const { id: item } of todo) {
      try {
        const step = { project: id, item, on };
        await send(step);
        made.push(step);
        setDone((was) => [...was, step]);
      } catch (e) {
        missed++;
        why = e;
      }
    }
    return missed ? sayRefused(on, missed, items.length, why) : "";
  }

  /** Makes the changes. Answers with whether all of them were made. */
  async function save(changes: Change[], said: string, open?: () => void): Promise<boolean> {
    stop.current = false;
    setErrors({});
    const made: Step[] = [];
    const bad: Record<string, string> = {};
    let at = 0;
    for (const c of changes) {
      if (stop.current) break;
      setRun({ at: ++at, total: changes.length, stopping: false });
      const error = await change(c, made);
      if (error) bad[c.id] = error;
    }
    setRun(null);
    setErrors(bad);
    const saved = at - Object.keys(bad).length;
    setEnded((was) => ({ saved: was.saved + saved, stopped: at < changes.length }));
    rememberProjects(changes.slice(0, at).filter((c) => c.on && !bad[c.id]).map((c) => c.id));
    const all = saved === changes.length;
    if (all) toast({ text: said, undo: () => void undo(made), ...(open && { open: { run: open } }) });
    return all;
  }

  /** Puts back what one save did. It works after the dialog has closed. */
  async function undo(made: Step[]) {
    try {
      for (const step of [...made].reverse()) await send({ ...step, on: !step.on });
      toast({ text: "Undone. The projects are as they were." });
    } catch {
      toast({ text: "Not everything was undone. Open Add to project to see where it is now." });
    }
  }

  return {
    holds: holds as Holds, run, errors, ended, save,
    stop: () => {
      stop.current = true;
      setRun((r) => r && { ...r, stopping: true });
    },
    /** A choice made again is not what was refused. */
    clear: (id: string) => {
      setErrors(({ [id]: _, ...rest }) => rest);
      setEnded((was) => ({ ...was, stopped: false }));
    },
  };
}
