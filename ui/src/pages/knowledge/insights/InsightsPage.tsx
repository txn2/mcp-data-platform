import { Fragment, useState } from "react";
import { BookCheck, Check, Lightbulb, Pencil, Replace, Undo2, X } from "lucide-react";

import { useInsights, type Insight, type InsightsOf, type Picked, type Waiting } from "@/api/portal/hooks/insights";
import { useListViews } from "@/api/portal/hooks/listViews";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import type { Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import type { ListFilter } from "@/components/ui/list-filters";
import { Status } from "@/components/ui/status";
import { Gap } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import type { ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { useReviews } from "@/lib/useReviews";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { KnowledgeFrame, type KnowledgePageProps } from "../parts/KnowledgeFrame";
import { insightPath, insightsPath, readInsights } from "./address";
import { useInsightActions, type InsightActions } from "./useInsightActions";
import { daysSince, explained, KIND, LONG_WAIT, sayWait, STATUS, SURE, wordOf } from "./words";

const REVIEW_ABOUT = "Facts about the data that people and their assistants reported. Approve the ones that are true. Approved insights can be added to Knowledge pages and the catalog.";
const MOST = 500;

const EMPTY: Record<InsightsOf, { title: string; text: string }> = {
  mine: {
    title: "You have no insights yet",
    text: "When you tell your assistant something true about your data, ask it to keep that as an insight. For example: “Store 17 is closed on Mondays. Keep that as an insight.” Or: “The column amount is before tax. Keep that.” Someone who knows the subject reviews it, and then everyone can find it.",
  },
  review: { title: "Nothing waits for a review", text: "Insights about your data appear here for you to approve or decline." },
  everyone: { title: "There are no insights yet", text: "When someone finds out something about your data, it is listed here." },
};

type List = ReturnType<typeof useInsights>;

const aboutText = ({ tables, hidden_tables: hidden }: Insight) => {
  const more = tables.length - 1 + hidden;
  if (tables.length === 0) return hidden ? plural(hidden, "hidden table") : "None";
  return more > 0 ? `${tables[0]!.name} and ${more} more` : tables[0]!.name;
};

const about: ListColumn<Insight> = { id: "table", label: "About", text: aboutText, width: 150, order: "text", cell: (i) => (i.tables.length + i.hidden_tables === 0 ? <Gap kind="none" /> : aboutText(i)) };
const kind: ListColumn<Insight> = { id: "kind", label: "Kind", text: (i) => wordOf(KIND, i.kind), width: 130, order: "text" };
const sure: ListColumn<Insight> = { id: "sure", label: "How sure", text: (i) => wordOf(SURE, i.sure), width: 100, order: "text" };
const found: ListColumn<Insight> = { id: "found", label: "Found", text: (i) => sayWhen(new Date(i.found_at)), width: 104, order: "time" };
/** An approved insight reaches nobody by itself. */
const standing = (i: Insight) => <Status word={wordOf(STATUS, i.status)} why={i.status === "approved" ? "not yet added to a page or the catalog" : undefined} className="max-w-full whitespace-nowrap" />;
const status: ListColumn<Insight> = { id: "status", label: "Status", text: (i) => wordOf(STATUS, i.status), cell: standing, width: 170, order: "text" };

function Wait({ insight }: { insight: Insight }) {
  return <span className={daysSince(insight.since) > LONG_WAIT ? "font-medium text-warn" : undefined}>{sayWait(insight.since)}</span>;
}

/** The columns of each list, the most telling first. */
function columnsOf(of: InsightsOf, { nameOf }: List): ListColumn<Insight>[] {
  const foundBy: ListColumn<Insight> = { id: "found_by", label: "Found by", text: (i) => nameOf(i.found_by), width: 130, order: "text" };
  const reviewedBy: ListColumn<Insight> = { id: "reviewed_by", label: "Reviewed by", text: (i) => (i.reviewed_by ? nameOf(i.reviewed_by) : "Nobody yet"), width: 130, order: "text" };
  if (of === "mine") return [status, found, kind, about, { ...sure, hidden: true }, { ...reviewedBy, hidden: true }];
  if (of === "everyone") return [status, found, foundBy, reviewedBy, { ...kind, hidden: true }, { ...sure, hidden: true }, { ...about, hidden: true }];
  return [{ id: "found", label: "Waiting for", text: (i) => sayWait(i.since), cell: (i) => <Wait insight={i} />, width: 110, order: "time" }, foundBy, kind, sure, about];
}

function filtersOf(of: InsightsOf, { choices }: List): ListFilter[] {
  const by = (id: string, label: string, nobody?: string): ListFilter => ({ id, label, options: choices(id, (v) => (v === "" ? nobody : undefined)) });
  const all: Record<string, ListFilter> = {
    status: { id: "status", label: "Status", options: explained(STATUS, choices("status")) },
    kind: { id: "kind", label: "Kind", options: explained(KIND, choices("kind")) },
    sure: { id: "sure", label: "How sure", options: explained(SURE, choices("sure")) },
    table: by("table", "Table"),
    found_by: by("found_by", "Found by"),
    reviewed_by: by("reviewed_by", "Reviewed by", "Nobody yet"),
    came_back: { id: "came_back", label: "Came back", kind: "only", options: choices("came_back") },
  };
  const shown: Record<InsightsOf, string[]> = {
    mine: ["status", "kind", "table", "sure", "reviewed_by"],
    review: ["kind", "found_by", "table", "sure", "came_back"],
    everyone: ["status", "kind", "found_by", "reviewed_by", "table", "sure"],
  };
  return shown[of].map((id) => all[id]!);
}

/** What can be done with an insight from its row, by how it stands. */
function rowActions(insight: Insight, of: InsightsOf, actions: InsightActions): Action[] {
  const ask = (what: Parameters<InsightActions["ask"]>[0]) => () => actions.ask(what, insight);
  if (of === "mine") {
    if (insight.status === "waiting") return [{ id: "correct", label: "Correct it…", icon: Pencil, onSelect: ask("correct") }, { id: "take-back", label: "Take it back…", icon: Undo2, onSelect: ask("take-back") }];
    return insight.status === "declined" ? [{ id: "correct", label: "Correct it and send it again…", icon: Pencil, onSelect: ask("correct") }] : [];
  }
  const reason = actions.approving === insight.id ? "It is being approved" : undefined;
  if (insight.status === "waiting") {
    return [
      { id: "approve", label: "Approve", icon: Check, reason, onSelect: () => void actions.approveInList(insight) },
      { id: "decline", label: "Decline…", icon: X, reason, onSelect: ask("decline") },
      { id: "outdate", label: "Something replaces it…", icon: Replace, reason, onSelect: ask("outdate") },
    ];
  }
  if (insight.status === "approved") return [{ id: "decline", label: "Decline after all…", icon: X, onSelect: ask("decline") }];
  return insight.status === "applied" ? [{ id: "outdate", label: "It is out of date…", icon: Replace, onSelect: ask("outdate") }] : [];
}

/** "7 insights wait. The oldest has waited for 41 days." */
function HowManyWait({ waiting: { count, oldest_at: oldest, over_30_days: long } }: { waiting: Waiting }) {
  if (count === 0) return null;
  const days = oldest ? daysSince(oldest) : 0;
  return (
    <p>
      <b>{count === 1 ? "1 insight waits" : `${sayCount(count)} insights wait`}.</b>
      {days > 0 && ` ${count > 1 ? "The oldest" : "It"} has waited for ${plural(days, "day")}${long > 1 ? `, and ${sayCount(long)} for more than ${LONG_WAIT}` : ""}.`}
    </p>
  );
}

const SIDES: { value: InsightsOf; label: string; text: string }[] = [
  { value: "review", label: "What waits for a review", text: "To review" },
  { value: "mine", label: "What you and your assistant found", text: "Mine" },
  { value: "everyone", label: "What everyone found", text: "Everyone’s" },
];

/** Insights: the reader's own, and for a reviewer what waits and what was decided (#3338, #3339). */
export function InsightsPage({ currentPath, onNavigate }: KnowledgePageProps) {
  const reviews = useReviews();
  const { of } = readInsights(currentPath, reviews);
  return (
    <KnowledgeFrame tab="insights" about={of === "mine" ? undefined : REVIEW_ABOUT} onNavigate={onNavigate}>
      {reviews && <SegmentedControl className="w-fit" label="Whose insights" value={of} onChange={(next) => onNavigate(insightsPath(next), { replace: true })} options={SIDES} />}
      {/* Its own key: what is selected in one list is not in another. */}
      <InsightList key={of} of={of} currentPath={currentPath} onNavigate={onNavigate} />
    </KnowledgeFrame>
  );
}

const TITLE: Record<InsightsOf, string> = { mine: "Your insights", review: "Insights to review", everyone: "Everyone’s insights" };

function InsightList({ of, currentPath, onNavigate }: KnowledgePageProps & { of: InsightsOf }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useInsights(state, of);
  const views = useListViews(`insights-${of}`, []);
  const [chosen, setChosen] = useState<Picked>(new Map());
  // Each keeps the version that was on the screen when it was chosen. The list may be read again after that.
  const choose = (ids: Set<string>) => setChosen(new Map([...ids].map((id) => [id, chosen.get(id) ?? list.query.data?.items.find((i) => i.id === id)?.version ?? ""])));
  const actions = useInsightActions({ of, state, onManyDone: () => setChosen(new Map()) });
  const waiting = list.query.data?.waiting;
  const askMany = (what: "approve-many" | "decline-many") => () => actions.askMany(what, chosen);

  return (
    <>
      <ListPage
        {...list}
        within="tab"
        title={TITLE[of]}
        holds="The insights"
        nouns={["insight", "insights"]}
        icon={Lightbulb}
        state={state}
        onState={onState}
        startSort={of === "review" ? { key: "found", dir: "asc" } : { key: "found", dir: "desc" }}
        nameLabel="What was found"
        ranked={false}
        columns={columnsOf(of, list)}
        rowOf={(i) => rowOf(i, { of, state, list, actions, onNavigate })}
        wraps
        filters={filtersOf(of, list)}
        searchLabel="Search insights and their tables"
        views={views}
        selection={of === "review" ? {
          ids: new Set(chosen.keys()),
          onChange: choose,
          max: MOST,
          actions: [[{ id: "approve", label: "Approve", icon: Check, onSelect: askMany("approve-many") }, { id: "decline", label: "Decline…", icon: X, onSelect: askMany("decline-many") }]],
        } : undefined}
        intro={of === "review" && waiting && <HowManyWait waiting={waiting} />}
        emptyTitle={EMPTY[of].title}
        empty={<>{EMPTY[of].text}{of === "review" && <span className="mt-3 block"><Button type="button" variant="outline" onClick={() => onNavigate(insightsPath("everyone"))}><BookCheck aria-hidden />See what was decided</Button></span>}</>}
      />
      {actions.dialogs}
    </>
  );
}

interface RowContext {
  of: InsightsOf;
  state: ListState;
  list: List;
  actions: InsightActions;
  onNavigate: KnowledgePageProps["onNavigate"];
}

function rowOf(insight: Insight, { of, state, list, actions, onNavigate }: RowContext): ListRow {
  const path = insightPath(insight.id, of, state);
  const days = daysSince(insight.since);
  const first = of === "review" ? (days === 0 ? "new today" : <span key="wait" className={days > LONG_WAIT ? "font-medium text-warn" : undefined}>waits {plural(days, "day")}</span>) : <Fragment key="status">{standing(insight)}</Fragment>;
  const mark = insight.came_back && of !== "mine";
  return {
    id: insight.id,
    name: insight.name,
    href: inBase(path),
    onOpen: () => onNavigate(path),
    mark: mark && <span className="rounded-sm border bg-muted px-1.5 text-xs text-muted-foreground" title="The change it was written with was undone">Came back</span>,
    line: [first, ...(of === "review" ? [] : [sayWhen(new Date(insight.found_at))]), ...(of === "mine" ? [] : [list.nameOf(insight.found_by)]), wordOf(KIND, insight.kind)],
    actions: [rowActions(insight, of, actions)],
  };
}

