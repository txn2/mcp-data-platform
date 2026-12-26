import { useEffect, useMemo, useRef, useState } from "react";

import { runTool, useRan, type ToolAnswer, type ToolPage } from "@/api/admin/hooks/tools";
import { whyNot } from "@/lib/discussion";
import { toast } from "@/lib/toast";
import { argsOf, type Arg } from "../args";
import { readValues } from "./check";
import { draftsOf, valuesOf, type DraftValues } from "./draft";

export type Values = Record<string, unknown>;

/** How a run ended. `lost` is a server that did not answer, `stopped` a reader who did not wait. */
export type RunEnd = ToolAnswer["outcome"] | "lost" | "stopped" | "not_run";

export interface Run {
  id: number;
  at: string;
  values: Values;
  persona: string | null;
  end: RunEnd;
  took: number;
  answer?: ToolAnswer;
  /** Why it did not run. */
  why?: string;
}

interface Typed {
  values: DraftValues;
  /** The same values as text, while they are written as JSON. */
  json: string | null;
  persona: string | null;
}

/** What was typed for each tool stays while the portal is open, so leaving a page loses nothing. */
const typed = new Map<string, Typed>();
export const forgetTyped = () => typed.clear();

let last = 0;
const statusOf = (e: unknown) => (e as { status?: number }).status ?? 0;
const isRefusal = (e: unknown) => statusOf(e) >= 400 && statusOf(e) < 500;

const nothing = (args: Arg[]): Typed => ({ values: draftsOf(args, {}), json: null, persona: null });

/** Calls the tool, and says how that ended whatever happens. */
async function call(name: string, values: Values, persona: string | null, signal: AbortSignal): Promise<Pick<Run, "end" | "answer" | "why">> {
  try {
    const answer = await runTool(name, { arguments: values, ...(persona && { persona }) }, signal);
    return { end: answer.outcome, answer };
  } catch (e) {
    if (signal.aborted) return { end: "stopped" };
    return isRefusal(e) ? { end: "not_run", why: whyNot(e) } : { end: "lost" };
  }
}

/** What is typed, the runs of this visit and the one that is running. It lives as long as the tool's page, whichever tab is open. */
export function useTrying(tool: ToolPage) {
  const { name } = tool;
  const args = useMemo(() => argsOf(tool.arguments, tool.added).filter((a) => !a.own), [tool.arguments, tool.added]);
  const [now, setNow] = useState<Typed>(() => typed.get(name) ?? nothing(args));
  const [problem, setProblem] = useState("");
  const [runs, setRuns] = useState<Run[]>([]);
  const [shown, setShown] = useState<number | null>(null);
  const [running, setRunning] = useState<{ since: number; values: Values } | null>(null);
  const stop = useRef<AbortController | null>(null);
  const ran = useRan();
  useEffect(() => () => stop.current?.abort(), []);

  const change = (part: Partial<Typed>) => {
    const next = { ...now, ...part };
    typed.set(name, next);
    setNow(next);
  };
  const values = () => (now.json === null ? valuesOf(args, now.values) : readValues(args, now.json, { whole: false }).values);

  /** Fills in other values, with a way back to the ones that were there. */
  const fill = (next: Values, persona: string | null, said?: string) => {
    const before = now;
    change({ values: draftsOf(args, next), json: now.json === null ? null : JSON.stringify(next, null, 2), persona });
    setProblem("");
    if (said) toast({ text: said, undo: () => change(before) });
  };

  const asJson = (on: boolean): boolean => {
    if (on === (now.json !== null)) return true;
    if (on) {
      change({ json: JSON.stringify(valuesOf(args, now.values), null, 2) });
      return true;
    }
    // What is missing can be filled in there. What the form cannot show would be lost.
    const read = readValues(args, now.json ?? "", { whole: false });
    setProblem(read.problem);
    if (!read.problem) change({ values: draftsOf(args, read.values), json: null });
    return !read.problem;
  };

  const writeJson = (json: string) => {
    change({ json });
    if (problem) setProblem(readValues(args, json, { whole: true }).problem);
  };
  const jsonIsRight = () => {
    if (now.json === null) return true;
    const read = readValues(args, now.json, { whole: true });
    setProblem(read.problem);
    return !read.problem;
  };

  const run = async (again?: Run) => {
    if (running) return;
    const sent = again?.values ?? values();
    const persona = again ? again.persona : now.persona;
    const since = Date.now();
    const control = new AbortController();
    stop.current = control;
    setRunning({ since, values: sent });
    const ended = await call(name, sent, persona, control.signal);
    const next: Run = { id: ++last, at: new Date(since).toISOString(), values: sent, persona, took: ended.answer?.took_ms ?? Date.now() - since, ...ended };
    setRuns((all) => [next, ...all]);
    setShown(next.id);
    setRunning(null);
    ran();
  };

  const clearRuns = () => {
    const before = { runs, shown };
    setRuns([]);
    setShown(null);
    toast({ text: "The list was cleared", undo: () => { setRuns(before.runs); setShown(before.shown); } });
  };

  const one = runs.find((r) => r.id === shown);
  return {
    args, now, change, fill, problem, writeJson, asJson, jsonIsRight, values,
    runs, shown: one, show: setShown, clearRuns, running, run,
    stop: () => stop.current?.abort(),
    /** What is typed now is what the shown run was sent. */
    same: one ? JSON.stringify(values()) === JSON.stringify(one.values) && now.persona === one.persona : true,
  };
}

export type Trying = ReturnType<typeof useTrying>;
