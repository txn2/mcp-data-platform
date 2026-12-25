import type { ReactNode } from "react";
import { Pencil } from "lucide-react";

import type { InsightDetail, Said, Target } from "@/api/portal/hooks/insights";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { Status } from "@/components/ui/status";
import { ItemLink } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { sayDateAndHour, sayWhen } from "@/lib/values";
import { changePath } from "../changes/address";
import type { Navigate } from "../parts/KnowledgeFrame";
import { RefLink } from "../parts/RefLink";
import { Part } from "../parts/ThingPage";
import { useIsMe } from "../parts/useIsMe";
import { STATUS } from "./words";
import { Wrote } from "./Wrote";

interface StandingProps {
  insight: InsightDetail;
  /** It is the reader's own. */
  mine: boolean;
  onCorrect: () => void;
  onNavigate: Navigate;
}

function useBy(said: Pick<Said, "by" | "at"> | undefined): string {
  const name = useName(said?.by);
  const me = useIsMe(said?.by);
  if (!said) return "";
  return `${me ? "you" : name ?? (said.by || "someone")}${said.at ? `, ${sayDateAndHour(new Date(said.at))}` : ""}`;
}

/** "a", "a and b", "a, b and c", each of which opens. */
function Places({ where, onNavigate }: { where: Target[]; onNavigate: Navigate }) {
  if (where.length === 0) return <>a page or the catalog</>;
  return where.map((t, i) => (
    <span key={`${t.reference ?? ""}${t.name}`}>
      {i > 0 && (i === where.length - 1 ? " and " : ", ")}
      {t.state ? <><s>{t.name}</s> <span className="text-muted-foreground">({t.state === "trash" ? "in Trash" : "deleted"})</span></> : <RefLink reference={t.reference} name={t.name} kind={t.kind} onNavigate={onNavigate} />}
    </span>
  ));
}

function Note({ insight }: { insight: InsightDetail }) {
  const { decision } = insight;
  if (decision?.note) return <Wrote by={decision.by} note={decision.note} />;
  return insight.status === "declined" ? <p className="text-muted-foreground">No reason was given.</p> : null;
}

const ONLY = "only you, your assistant and the people who review can find it";

/** It was in a page or the catalog, and that was undone. */
function CameBack({ insight: { came_back: back, written }, onNavigate }: StandingProps) {
  if (!back || !written) return null;
  const { undone } = written;
  return (
    <>
      <p>It was approved and written into <Places where={written.where} onNavigate={onNavigate} /> before. That change was undone, so the insight needs a new decision.</p>
      {undone?.reason && <Wrote by={undone.by} note={undone.reason} />}
    </>
  );
}

function SentAgain({ insight: { declined_before: before, since } }: StandingProps) {
  if (!before) return null;
  return (
    <>
      <p>It was declined{before.at && ` ${sayWhen(new Date(before.at))}`} and sent again {sayWhen(new Date(since))}.</p>
      {before.note && <Wrote by={before.by} note={before.note} then />}
    </>
  );
}

function Waits(props: StandingProps) {
  return (
    <>
      <CameBack {...props} />
      {props.mine && <p>Until someone reviews it, {ONLY}.{props.insight.decided_soon && " Most are decided within a week."}</p>}
      <SentAgain {...props} />
    </>
  );
}

function Applied({ insight, onNavigate }: StandingProps) {
  const { written, decision } = insight;
  const by = useBy(decision);
  const change = written?.change && changePath(written.change);
  return (
    <>
      <p>{written?.at ? `Since ${sayDateAndHour(new Date(written.at))} it stands in ` : "It stands in "}<Places where={written?.where ?? []} onNavigate={onNavigate} />. Everyone and every assistant can find it.</p>
      {by && <p className="text-muted-foreground">Approved by {by}</p>}
      {change && <ItemLink name="See what was changed" href={inBase(change)} onOpen={() => onNavigate(change)} />}
      <Note insight={insight} />
    </>
  );
}

function SaidBy({ insight: { replaced_by: other }, onNavigate }: Pick<StandingProps, "insight" | "onNavigate">) {
  if (!other) return <>Nothing was named that replaces it.</>;
  if (!other.name) return <>What replaces it is something that you may not open.</>;
  return <><RefLink reference={other.reference} name={other.name} kind={other.kind ?? "other"} onNavigate={onNavigate} /> says it now.</>;
}

function Outdated({ insight, onNavigate }: StandingProps) {
  const { written, decision } = insight;
  const by = useBy(decision);
  return (
    <>
      <p>{by && `By ${by}. `}<SaidBy insight={insight} onNavigate={onNavigate} /> It no longer appears in search.{written && " What it wrote stays where it is, until someone changes it."}</p>
      <Note insight={insight} />
    </>
  );
}

function Approved({ insight, mine }: StandingProps) {
  const by = useBy(insight.decision);
  return (
    <>
      <p>{by && `By ${by}. `}{mine ? `A reviewer’s assistant still has to add it to a page or the catalog. Until then, ${ONLY}.` : "Nothing is changed yet. Ask your assistant to “apply the approved insights”, and it writes them into a page or the catalog."}</p>
      <Note insight={insight} />
    </>
  );
}

function Declined({ insight, mine, onCorrect }: StandingProps) {
  const by = useBy(insight.decision);
  return (
    <>
      <p>{by && `By ${by}. `}{mine ? "Your assistant no longer uses it. It stays in your insights." : "Assistants do not use it."}</p>
      <Note insight={insight} />
      {insight.may.correct && <div><Button type="button" variant="outline" onClick={onCorrect}><Pencil aria-hidden />Correct it and send it again</Button></div>}
    </>
  );
}

const SAID: Record<InsightDetail["status"], (props: StandingProps) => ReactNode> = { waiting: Waits, approved: Approved, applied: Applied, declined: Declined, outdated: Outdated };

/** How an insight stands, who decided, and what that means for the reader. */
export function InsightStanding(props: StandingProps) {
  const { insight, mine } = props;
  const Text = SAID[insight.status];
  // For a reviewer, that it waits is said by the question beside it.
  if (insight.status === "waiting" && !mine && !insight.came_back && !insight.declined_before) return null;
  return <Part title={<Status word={STATUS[insight.status].word} />}><Text {...props} /></Part>;
}
