import { useMemo, useState } from "react";

import type { FlowGraph, RunFlow, VersionFlow } from "@/api/automations/flow";
import type { One } from "../page/useOne";
import { isIn, lineAt, linesOf, stagesOf, type StepLine } from "./lines";
import { failedAt, markOf, type Mark } from "./runOnSteps";
import { treeOf } from "./tree";

/** The steps of a version, and the run whose results are shown on them. */
export interface Told {
  one: One;
  graph: FlowGraph;
  names: VersionFlow["step_names"];
  version: number;
  run?: RunFlow;
  /** The run was chosen in the address. Otherwise it is the last one. */
  chosen?: boolean;
}

/** Which step is selected, and which stages are open. */
export function useFlow({ graph, names, run, chosen }: Pick<Told, "graph" | "names" | "run" | "chosen">) {
  const tree = useMemo(() => treeOf(graph), [graph]);
  const lines = useMemo(() => linesOf(tree, graph, names), [tree, graph, names]);
  const steps = useMemo(() => lines.flatMap((l) => (l.kind === "stage" ? l.lines : [l])).filter((l): l is StepLine => l.kind === "step"), [lines]);
  const failed = run && lineAt(tree, failedAt(run));
  const [selected, setSelected] = useState<string>();
  const [folds, setFolds] = useState<Record<string, boolean>>({});
  const stages = stagesOf(lines);
  const isOpen = (id: string) => folds[id] ?? stages.some((s) => s.id === id && isIn(s, failed));
  const which = chosen ? "this" : "the last";
  const select = (id: string | undefined) => {
    setSelected(id);
    const around = stages.find((s) => isIn(s, id));
    if (around) setFolds((f) => ({ ...f, [around.id]: true }));
  };
  return {
    lines,
    steps,
    failed,
    selected: steps.find((s) => s.id === selected),
    select,
    stages,
    isOpen,
    fold: (id: string) => setFolds((f) => ({ ...f, [id]: !isOpen(id) })),
    foldAll: (open: boolean) => { setSelected(undefined); setFolds(Object.fromEntries(stages.map((s) => [s.id, open]))); },
    /** What the run did at a step. A step of the last run that went well says nothing. */
    markOf: (id: string): Mark | undefined => {
      if (!run) return undefined;
      const mark = id === failed ? markOf(failedAt(run)!, run, which) : markOf(id, run, which);
      return mark.state === "ok" && !chosen ? undefined : mark;
    },
  };
}

export type Flow = ReturnType<typeof useFlow>;
