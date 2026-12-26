import { useMemo, useState, type ReactNode } from "react";

import type { FlowGraph, RunFlow, VersionFlow } from "@/api/automations/flow";
import type { One } from "../page/useOne";
import { failedAt, isGoing, isPlaced, markOf, wasReached } from "./runOnSteps";
import type { Shown } from "./shown";
import { closedAtFirst, flat, stepsIn, treeOf, type Item } from "./tree";

/** The steps of a version, and the run that is shown on them. */
export interface Told {
  one: One;
  graph: FlowGraph;
  names: VersionFlow["step_names"];
  version: number;
  run?: RunFlow;
  at?: string;
}

/** Which step is open, and which functions are closed. */
export function useSteps({ graph, run }: Told) {
  const tree = useMemo(() => treeOf(graph), [graph]);
  const failed = run && failedAt(run);
  const [open, setOpen] = useState<string>();
  const [folds, setFolds] = useState<Record<string, boolean>>({});
  const closed = useMemo(() => {
    const first = closedAtFirst(tree, failed);
    return new Set(flat(tree).filter((x) => folds[x.id] ?? first.has(x.id)).map((x) => x.id));
  }, [tree, failed, folds]);
  const steps = useMemo(() => stepsIn(tree), [tree]);
  const choose = (id: string | undefined) => {
    setOpen(id);
    if (!id) return;
    const around = flat(tree).filter((x) => x.kind === "function" && stepsIn(x.items).some((s) => s.id === id));
    if (around.length > 0) setFolds((f) => ({ ...f, ...Object.fromEntries(around.map((x) => [x.id, false])) }));
  };
  const close = () => {
    const button = document.getElementById(`step-${open}`);
    setOpen(undefined);
    button?.focus();
  };
  const numbers = useMemo(() => new Map(steps.map((s) => [s.id, s.no])), [steps]);
  return { tree, steps, numbers, open: steps.find((s) => s.id === open), choose, close, closed, fold: (id: string) => setFolds((f) => ({ ...f, [id]: !closed.has(id) })) };
}

export type Steps = ReturnType<typeof useSteps>;

/** What the list and the drawing ask about a step. */
export function shownOf(told: Told, at: Steps, onLine: (line: number) => void, detail: ReactNode): Shown {
  const { run } = told;
  const placed = run && isPlaced(run) ? run : undefined;
  const failed = placed && failedAt(placed);
  return {
    names: told.names,
    mark: (step) => (placed ? markOf(step.id, step.kind, placed) : null),
    missed: (item: Item) => Boolean(placed) && item.id !== failed && !wasReached(item, placed!),
    failed: (id) => id === failed,
    notReached: placed && isGoing(placed) ? "Not yet" : "Not reached",
    chosen: at.open?.id,
    onChoose: (id) => (at.open?.id === id ? at.close() : at.choose(id)),
    closed: at.closed,
    onFold: at.fold,
    onLine,
    detail,
  };
}

