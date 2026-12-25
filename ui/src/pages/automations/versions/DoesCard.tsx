import type { ReactNode } from "react";

import { useVersionFlow, type FlowStep, type VersionFlow } from "@/api/automations/flow";
import type { OneVersion, SavedVersion } from "@/api/automations/versions";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { plural, sayCount } from "@/lib/values";
import { DOES, doesOf, mistakeOf, wordsOf } from "../flow/stepWords";
import type { One } from "../page/useOne";
import { Few } from "../parts/Few";

type Mark = "new" | "changed" | "gone";

const MARKS: Record<Mark, { word: string; variant: "default" | "muted" | "outline" }> = {
  new: { word: "New", variant: "default" },
  changed: { word: "Changed", variant: "outline" },
  gone: { word: "No longer", variant: "muted" },
};
/** What the server calls it. Read from the newer to the older, new and gone change places. */
const OF: Record<string, Mark> = { added: "new", changed: "changed", removed: "gone" };
const OTHER_WAY: Record<Mark, Mark> = { new: "gone", changed: "changed", gone: "new" };

const Marked = ({ mark, children }: { mark: Mark; children: ReactNode }) => (
  <li className="flex items-baseline gap-2 py-1"><Badge variant={MARKS[mark].variant} className="w-19">{MARKS[mark].word}</Badge><span className="min-w-0 wrap-anywhere">{children}</span></li>
);

function Step({ step, names }: { step: FlowStep; names: VersionFlow["step_names"] }) {
  const { name, on } = wordsOf(step, names);
  const Icon = DOES[doesOf(step)].icon;
  return <><Icon aria-hidden className="mr-1.5 inline size-4 align-text-bottom text-muted-foreground" />{name}{on && <span className="text-muted-foreground">, {on}</span>}</>;
}

const isChanged = (n: FlowStep) => Boolean(n.change && OF[n.change]);

/** The steps that one version has and the other has not. */
export const ChangedSteps = ({ flow: { nodes, step_names: names } }: { flow: VersionFlow }) => (
  <ul>{nodes.filter(isChanged).map((n) => <Marked key={n.id} mark={OF[n.change!]!}><Step step={n} names={names} /></Marked>)}</ul>
);

/** The questions of a run that are different. */
function RunForm({ form, forward }: { form: SavedVersion["form"]; forward: boolean }) {
  const rows = (["new", "changed", "gone"] as const).flatMap((k) => (form[k] ?? []).map((name) => ({ name, mark: forward ? k : OTHER_WAY[k] })));
  if (rows.length === 0) return null;
  return <div><h4 className="font-semibold">Run form</h4><ul>{rows.map((r) => <Marked key={r.mark + r.name} mark={r.mark}>{r.name}</Marked>)}</ul></div>;
}

function Steps({ flow, form, forward }: { flow: VersionFlow; form: SavedVersion["form"]; forward: boolean }) {
  const { nodes, step_names: names } = flow;
  const changed = nodes.some(isChanged);
  const same = nodes.filter((n) => !n.change);
  return (
    <>
      {changed ? <ChangedSteps flow={flow} /> : (
        <p className={nodes.length > 0 ? undefined : "text-muted-foreground"}>{nodes.length > 0 ? "It reads, writes and makes the same things as before." : "Neither version reads or writes anything."}</p>
      )}
      <RunForm form={form} forward={forward} />
      {changed && same.length > 0 && (
        <details>
          <summary className="cursor-pointer text-link max-md:py-3">{plural(same.length, "step")} without a change</summary>
          <ul className="pt-1">{same.map((n) => <li key={n.id} className="py-1 wrap-anywhere"><Step step={n} names={names} /></li>)}</ul>
        </details>
      )}
    </>
  );
}

interface Props {
  one: One;
  /** The older one, and the newer. */
  from: number;
  to: number;
  form: SavedVersion["form"];
  /** false: the server compared the older one with the newer. */
  forward: boolean;
}

/** What is different in what it reads, writes and makes, without its code. */
export function DoesCard({ one, from, to, form, forward }: Props) {
  const older = useVersionFlow(one.id, from);
  const { data, isError, refetch } = useVersionFlow(one.id, to, from);
  const wrong = [older.data, data].find((f) => f && !f.ok);
  const mistake = wrong && mistakeOf(wrong);
  const said = () => {
    if (wrong) return <p><b>The steps of version {sayCount(wrong.version)} cannot be shown.</b> {mistake && <>{mistake.line ? `Line ${sayCount(mistake.line)}: ` : ""}{mistake.message} </>}The changed lines are complete.</p>;
    if (data) return <Steps flow={data} form={form} forward={forward} />;
    return isError ? <NotLoaded small what="The steps" still="The changed lines are below." onRetry={() => void refetch()} /> : <LoadingRows rows={3} />;
  };
  return (
    <DocumentCard title="What it does" tools={to === one.full.contract.version && <Button type="button" variant="link" onClick={() => one.open("flow")}>Show the flow</Button>}>
      {said()}
    </DocumentCard>
  );
}

/** The same of a library, which only offers functions. */
export function FunctionsCard({ list, forward }: { list: NonNullable<OneVersion["functions"]>; forward: boolean }) {
  return (
    <DocumentCard title="Functions">
      {list.length === 0 ? <p className="text-muted-foreground">It has the same functions.</p> : (
        <Few items={list} most={8}>{(shown) => <ul>{shown.map((f) => <Marked key={f.name} mark={forward ? f.change : OTHER_WAY[f.change]}><code className="font-mono text-code">{f.name}</code></Marked>)}</ul>}</Few>
      )}
    </DocumentCard>
  );
}
