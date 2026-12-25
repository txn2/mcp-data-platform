import type { ReactNode } from "react";
import { TriangleAlert, Workflow } from "lucide-react";

import { useRunFlow, useVersionFlow, type FlowGraph } from "@/api/automations/flow";
import { useRun, useRunMore } from "@/api/automations/run";
import { Button } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { LoadingRows, Note, NotLoaded, Say } from "@/components/ui/say";
import { sayCount } from "@/lib/values";
import { hasDraft } from "../code/draft";
import type { One } from "../page/useOne";
import { useParams } from "../parts/useParams";
import { toLine } from "../routes";
import { asListed } from "../runPage/asListed";
import { ChooseRun } from "./ChooseRun";
import { FlowView } from "./FlowView";
import { FunctionsToLoad } from "./FunctionsToLoad";
import { mistakeOf } from "./stepWords";
import type { Told } from "./useSteps";

/** The run in the address, as the lists have it. */
function useListed(one: One, run: string) {
  const { data: detail } = useRun(one.id, run);
  const { data: more } = useRunMore(one.id, run, detail?.status);
  return { listed: detail && asListed(detail, more?.failure, one), at: detail?.started_at ?? detail?.created_at };
}

/** The code cannot be read, so it has no steps. */
function Unreadable({ graph, version, onLine }: { graph: FlowGraph; version: number; onLine: (line: number) => void }) {
  const mistake = mistakeOf(graph);
  const line = mistake?.line;
  return (
    <Say error icon={TriangleAlert} title={`The steps of version ${sayCount(version)} cannot be shown`} actions={line && <Button type="button" onClick={() => onLine(line)}>Show line {sayCount(line)}</Button>}>
      {line ? `Line ${sayCount(line)}: ` : ""}{mistake?.message} {mistake?.hint} The automation cannot run until this is changed.
    </Say>
  );
}

function Graph({ told, tools }: { told: Told; tools: ReactNode }) {
  const { one, graph, version } = told;
  const onLine = (line: number) => one.go(toLine(one, line, version));
  if (!graph.ok) return <Unreadable graph={graph} version={version} onLine={onLine} />;
  if (graph.library) return <FunctionsToLoad library={graph.library} onLine={onLine} />;
  if (graph.nodes.length === 0 && !told.run) {
    return <Say icon={Workflow} title="No steps to show" actions={<Button type="button" variant="outline" onClick={() => one.open("source")}>Go to Source</Button>}>This automation reads nothing from a connection, writes nothing and keeps nothing. It only works with its own values.</Say>;
  }
  return <FlowView told={told} tools={tools} />;
}

/** While there are no steps: they are being read, or could not be. */
function Instead({ what, asked, tools }: { what: string; asked: { isError: boolean; refetch: () => unknown }; tools: ReactNode }) {
  return <DocumentCard title="Flow" tools={tools}>{asked.isError ? <NotLoaded what={what} still="The automation is not affected." onRetry={() => void asked.refetch()} /> : <LoadingRows rows={5} />}</DocumentCard>;
}

type Choose = (run: string | null) => void;

/** The steps of the version that runs now. */
function Saved({ one, onChoose }: { one: One; onChoose: Choose }) {
  const { version } = one.full.contract;
  const asked = useVersionFlow(one.id, version);
  const tools = one.can && !one.row.library && <ChooseRun one={one} onChoose={onChoose} />;
  if (!asked.data) return <Instead what="The steps" asked={asked} tools={null} />;
  return <Graph told={{ one, graph: asked.data, names: asked.data.step_names, version }} tools={tools} />;
}

/** The steps of the version that a run ran, and what it did of them. */
function OfRun({ one, run, onChoose }: { one: One; run: string; onChoose: Choose }) {
  const asked = useRunFlow(one.id, run);
  const { listed, at } = useListed(one, run);
  const tools = <ChooseRun one={one} run={run} chosen={listed} onChoose={onChoose} />;
  if (!asked.data) return <Instead what="The steps of this run" asked={asked} tools={tools} />;
  const { graph, step_names: names, version } = asked.data;
  return <Graph told={{ one, graph, names, version, run: asked.data, at }} tools={tools} />;
}

/** What an automation does, step by step, and what one run did of it (#3408). */
export function FlowPart({ one }: { one: One }) {
  const { id, can, full: { source, contract }, row } = one;
  const { get, set } = useParams(one.currentPath, one.go);
  const run = can && !row.library ? get("run") : null;
  const choose: Choose = (to) => set({ run: to });
  return (
    <>
      {can && hasDraft(id, source) && <Note title={`These are the ${row.library ? "functions" : "steps"} of version ${sayCount(contract.version)}.`}>Your changes are shown here after you save them.</Note>}
      {run ? <OfRun key={run} one={one} run={run} onChoose={choose} /> : <Saved one={one} onChoose={choose} />}
    </>
  );
}
