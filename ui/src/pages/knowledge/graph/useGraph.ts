import { useMemo } from "react";

import { useAround, useEverything, useWay, type WebAnswer, type WebNode } from "@/api/portal/hooks/knowledgeWeb";
import type { DiagramFacts } from "@/lib/diagram";
import { toast } from "@/lib/toast";
import type { KnowledgePageProps } from "../parts/KnowledgeFrame";
import { readView, viewPath, type GraphView } from "./address";
import { allFacts, ALL_HEADS, aroundFacts, AROUND_HEADS, middleOf, wayFacts, wayHeads } from "./drawn";

const NOTHING: DiagramFacts = { nodes: [], edges: [] };

const FACTS: Record<GraphView["show"], (answer: WebAnswer, view: GraphView) => DiagramFacts> = {
  around: (answer, { off }) => aroundFacts(answer, off),
  all: allFacts,
  way: wayFacts,
};

/** What the address asks for, and the answers to it. */
function useAnswers(view: GraphView) {
  const isWay = view.show === "way";
  // For a way, these two say what its ends are called, also when nothing leads from one to the other.
  const around = useAround(view.show === "all" ? "" : view.around, isWay ? 1 : view.steps);
  const end = useAround(isWay ? view.to : "", 1);
  const everything = useEverything(view.tag, view.show === "all");
  const way = useWay(isWay ? view.around : "", view.to === view.around ? "" : view.to);
  const asked = { around, all: everything, way }[view.show];
  return { around, end, asked, found: way.data?.found };
}

/** The graph's page: what the address asks for, what came back, and the ways to ask for something else. */
export function useGraph({ currentPath, onNavigate }: KnowledgePageProps) {
  const view = useMemo(() => readView(currentPath), [currentPath]);
  const { around, end, asked, found } = useAnswers(view);
  const { data } = asked;
  const { show, only, off } = view;
  const offs = off.join();
  const facts = useMemo(() => (data ? FACTS[show](data, { ...readView(""), show, only, off: offs.split(",") }) : NOTHING), [data, show, only, offs]);
  const middle = view.around ? middleOf(around.data) : undefined;
  const heads = { around: AROUND_HEADS, all: ALL_HEADS, way: wayHeads(facts.nodes.length) }[show];

  const go = (next: Partial<GraphView>) => onNavigate(viewPath({ ...view, item: "", ...next }));
  /** Moves an item to the middle, from wherever it was found. */
  const center = (node: Pick<WebNode, "ref" | "name">) => {
    go({ show: "around", around: node.ref, to: "", only: "", off: [] });
    toast({ text: `“${node.name}” is in the middle`, undo: () => onNavigate(viewPath(view)) });
  };

  return {
    view, data, facts, middle, heads, found, go, center,
    end: view.to ? middleOf(end.data) : undefined,
    /** The answer to what was asked before, while the next one is on its way. */
    old: asked.isPlaceholderData,
    load: data ? undefined : (asked.isError && ((asked.error as { status?: number }).status === 404 ? ("gone" as const) : ("failed" as const))) || (asked.isFetching ? ("loading" as const) : undefined),
    again: () => void asked.refetch(),
    nodeOf: (ref: string) => data?.nodes.find((n) => n.ref === ref),
    pick: (item: string | null) => onNavigate(viewPath({ ...view, item: item ?? "" }), { replace: true }),
  };
}

export type Graph = ReturnType<typeof useGraph>;
