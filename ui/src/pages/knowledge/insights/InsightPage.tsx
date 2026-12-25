import { useEffect, useRef, useState } from "react";
import { Link, Pencil, Replace, Undo2, X } from "lucide-react";

import { changedSince } from "@/api/changes";
import { useInsight, useInsightPlace, type InsightDetail, type InsightsOf } from "@/api/portal/hooks/insights";
import { useName } from "@/api/portal/hooks/names";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { SideFact } from "@/components/ui/detail-fact";
import { StepButtons, useLetterKeys, type Neighbors } from "@/components/ui/list-sheet";
import { ItemLink } from "@/components/ui/values";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { useReviews } from "@/lib/useReviews";
import { plural, sayDateAndHour } from "@/lib/values";
import type { KnowledgePageProps, Navigate } from "../parts/KnowledgeFrame";
import { messageOf } from "../parts/sending";
import { loadOf, Part, ThingPage, upTo, type ThingPageProps } from "../parts/ThingPage";
import { useIsMe } from "../parts/useIsMe";
import { insightPath, insightsPath, readInsights, type InsightsAddress } from "./address";
import { DecisionButtons, InsightDecision, type DecisionProps, type Failure } from "./InsightDecision";
import { RelatedPages, RelatedTables, Suggested } from "./InsightEvidence";
import { InsightStanding } from "./InsightStanding";
import { useInsightActions, type InsightActions } from "./useInsightActions";
import { daysSince, KIND, LONG_WAIT, SURE, wordOf } from "./words";

const UP: Record<InsightsOf, string> = { review: "Insights to review", mine: "Insights", everyone: "Insights" };

const GONE = {
  own: { text: "This insight was withdrawn, or it belongs to someone else.", go: "Go to your insights" },
  review: { text: "The person who found it took it back, or the address is not complete.", go: "Go to the insights to review" },
};

/** Previous and Next among the insights to review. */
function useSteps(id: string, { of, state }: InsightsAddress, onNavigate: Navigate): Neighbors | undefined {
  const place = useInsightPlace(id, of, state, of === "review");
  if (!place || place.position === 0) return undefined;
  return {
    at: place.position - 1,
    total: place.total,
    onStep: (by) => {
      const to = by === 1 ? place.next : place.previous;
      if (to) onNavigate(insightPath(to, of, state), { replace: true });
    },
  };
}

/** Approving from this page, and why it was not saved. */
function useApprove(insight: InsightDetail | undefined, actions: InsightActions) {
  const [failed, setFailed] = useState<{ id: string } & Failure | null>(null);
  const approve = () => {
    if (!insight || actions.approving) return;
    setFailed(null);
    actions.approve(insight).catch((error: Error) => {
      const newer = changedSince(error) !== null;
      setFailed({ id: insight.id, newer, why: newer ? "It was corrected while you were reading. This is the new text." : messageOf(error) });
    });
  };
  return { approve, failure: failed && failed.id === insight?.id ? failed : null };
}

function menuOf(insight: InsightDetail, actions: InsightActions, link: string): Action[][] {
  const { may, status } = insight;
  const ask = (what: Parameters<InsightActions["ask"]>[0]) => () => actions.ask(what, insight);
  const change: (Action | false)[] = [
    may.correct && { id: "correct", label: status === "declined" ? "Correct it and send it again…" : "Correct it…", icon: Pencil, onSelect: ask("correct") },
    may.take_back && { id: "take-back", label: "Take it back…", icon: Undo2, onSelect: ask("take-back") },
    may.decline && { id: "decline", label: status === "approved" ? "Decline after all…" : "Decline…", icon: X, onSelect: ask("decline") },
    may.outdate && { id: "outdate", label: status === "applied" ? "It is out of date…" : "Something replaces it…", icon: Replace, onSelect: ask("outdate") },
  ];
  return [[{ id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(link) }], change.filter((a) => a !== false)];
}

function AboutInsight({ insight, mine, who, onNavigate }: { insight: InsightDetail; mine: boolean; who: string; onNavigate: Navigate }) {
  const session = insight.session && `/activity/sessions/${encodeURIComponent(insight.session)}`;
  return (
    <Part title="About this insight">
      <div className="grid gap-1.5">
        <SideFact label="Found by">{who}, with an assistant</SideFact>
        <SideFact label="When">{sayDateAndHour(new Date(insight.found_at))}</SideFact>
        <SideFact label="Kind">{wordOf(KIND, insight.kind)}</SideFact>
        <SideFact label="How sure">{wordOf(SURE, insight.sure)}<div className="text-muted-foreground">{mine ? "Original wording from your assistant" : "Original wording from the assistant"}</div></SideFact>
        {session && <SideFact label="Session"><ItemLink name="Open the session" href={inBase(session)} onOpen={() => onNavigate(session)} /></SideFact>}
      </div>
    </Part>
  );
}

function Line({ insight, who }: { insight: InsightDetail; who: string }) {
  const days = daysSince(insight.since);
  return (
    <>
      <span>{who}, {sayDateAndHour(new Date(insight.found_at))}</span>
      <span>{wordOf(KIND, insight.kind)}</span>
      {insight.status === "waiting" && days > LONG_WAIT && <span className="font-medium text-warn">waits for {plural(days, "day")}</span>}
    </>
  );
}

type Frame = Pick<ThingPageProps, "up" | "word" | "load" | "onAgain" | "gone">;

interface ShownProps {
  insight: InsightDetail;
  frame: Frame;
  /** The reader looks at it as somebody who reviews, not as the one who found it. */
  looks: boolean;
  steps?: Neighbors;
  actions: InsightActions;
  onNavigate: Navigate;
}

/** One insight: what was found, what it is compared with, and what was or is to be decided. */
export function InsightPage({ id, currentPath, onNavigate }: KnowledgePageProps & { id: string }) {
  const reviews = useReviews();
  const address = readInsights(currentPath, reviews);
  const { of, state } = address;
  const { data: insight, error, refetch } = useInsight(id);
  const mine = useIsMe(insight?.found_by);
  const list = insightsPath(of, state);
  const steps = useSteps(id, address, onNavigate);
  const actions = useInsightActions({
    of, state,
    // The next one that waits opens by itself; the last one leads back to the list.
    onDecided: of === "review" ? (next) => onNavigate(next ? insightPath(next, of, state) : list, { replace: true }) : undefined,
    onTakenBack: () => onNavigate(list, { replace: true }),
  });
  const frame: Frame = {
    up: upTo(onNavigate, UP[of], list),
    word: "insight",
    load: loadOf(insight !== undefined, error),
    onAgain: () => void refetch(),
    gone: reviews && of !== "mine" ? GONE.review : GONE.own,
  };
  return (
    <>
      {insight ? <InsightShown insight={insight} frame={frame} looks={reviews && (of !== "mine" || !mine)} steps={steps} actions={actions} onNavigate={onNavigate} /> : <ThingPage {...frame} name="" />}
      {actions.dialogs}
    </>
  );
}

function Header({ insight, own, steps, actions }: { insight: InsightDetail; own: boolean; steps?: Neighbors; actions: InsightActions }) {
  return (
    <>
      {steps && <StepButtons steps={steps} />}
      {own && insight.status === "waiting" && insight.may.correct && <Button type="button" variant="outline" onClick={() => actions.ask("correct", insight)}><Pencil aria-hidden />Correct it</Button>}
      <ActionMenu label="More for this insight" groups={menuOf(insight, actions, inBase(insightPath(insight.id)))} />
    </>
  );
}

/** What a reviewer compares it with. The pages and the proposal matter only until it is written. */
function Evidence({ insight, looks, onNavigate }: Pick<ShownProps, "insight" | "looks" | "onNavigate">) {
  const open = looks && insight.status !== "outdated" && insight.status !== "applied";
  return (
    <>
      <RelatedTables insight={insight} looking={looks} onNavigate={onNavigate} />
      {open && <RelatedPages insight={insight} onNavigate={onNavigate} />}
      {open && <Suggested insight={insight} />}
    </>
  );
}

function InsightShown({ insight, frame, looks, steps, actions, onNavigate }: ShownProps) {
  const name = useName(insight.found_by);
  const mine = useIsMe(insight.found_by);
  const who = mine ? "You" : name ?? insight.found_by;
  const { approve, failure } = useApprove(insight, actions);
  const page = useRef<HTMLDivElement>(null);
  const decides = looks && insight.may.approve;
  const decision: DecisionProps = {
    insight, mine, failure, approving: actions.approving === insight.id,
    onApprove: approve, onDecline: () => actions.ask("decline", insight), onOutdate: () => actions.ask("outdate", insight),
  };
  useLetterKeys(decides && !actions.open ? { a: approve, d: decision.onDecline } : {}, page);
  // The next one starts at its top, as a new page would.
  const was = useRef(insight.id);
  useEffect(() => {
    if (was.current !== insight.id) page.current?.scrollIntoView?.({ block: "start" });
    was.current = insight.id;
  }, [insight.id]);

  return (
    <div ref={page} className="scroll-mt-4">
      <ThingPage
        {...frame}
        name={insight.name}
        line={<Line insight={insight} who={who} />}
        actions={<Header insight={insight} own={mine && !looks} steps={steps} actions={actions} />}
        first={!insight.name_is_all && <Part title="What was found" quiet><MarkdownRenderer content={insight.text} bare /></Part>}
        top={(narrow) => {
          const standing = <InsightStanding insight={insight} mine={mine} onCorrect={() => actions.ask("correct", insight)} onNavigate={onNavigate} />;
          const question = looks && <InsightDecision {...decision} narrow={narrow} />;
          // What was decided before is read before it is decided again.
          return decides ? <>{standing}{question}</> : <>{question}{standing}</>;
        }}
        main={<Evidence insight={insight} looks={looks} onNavigate={onNavigate} />}
        side={<AboutInsight insight={insight} mine={mine} who={who} onNavigate={onNavigate} />}
        bar={decides && <><b className="max-md:sr-only">Is it true?</b><DecisionButtons {...decision} /></>}
      />
    </div>
  );
}
