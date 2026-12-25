import { useState } from "react";
import { CircleX, MessageSquare } from "lucide-react";

import { usePosts, type FeedbackWeek, type Post, type PostKind } from "@/api/admin/hooks/platformFeedback";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListFilter } from "@/components/ui/list";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { useIsMobile } from "@/hooks/useIsMobile";
import { inBase } from "@/lib/inApp";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { useSelection } from "@/lib/useSelection";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { useMarking } from "./marking";
import { ASKED, askedOf, EVERY, LISTS, plain, postPath, sayBenefit, sayStatus, secondOf, STATUS, STATUSES, statusOf, titleOf, type Go } from "./words";

const MOST = 500;

const StatusCell = ({ p }: { p: Post }) => <Status word={sayStatus(p)} tone={STATUS[p.status].tone} />;

const COMMON: ListColumn<Post>[] = [
  { id: "tool", label: "Tool", text: (p) => p.tool || "None", cell: (p) => (p.tool ? <code className="font-mono text-code">{p.tool}</code> : "None"), width: 160, order: "text" },
  { id: "st", label: "Status", text: sayStatus, cell: (p) => <StatusCell p={p} />, width: 130, order: "text" },
  { id: "cnt", label: "Reports", text: (p) => sayCount(p.report_count), width: 88, order: "amount", number: true },
  { id: "personas", label: "Personas", text: (p) => sayCount(p.personas), width: 92, order: "amount", number: true, hidden: true },
  { id: "last", label: "Last report", text: (p) => p.last_reported_at, cell: (p) => <When at={p.last_reported_at} />, width: 116, order: "time" },
  { id: "first", label: "First report", text: (p) => p.created_at, cell: (p) => <When at={p.created_at} />, width: 116, order: "time", hidden: true },
];

const COLUMNS: Record<PostKind, ListColumn<Post>[]> = {
  blocked: COMMON,
  improvement: [
    { id: "ben", label: "What it would change", text: (p) => p.benefit || "Not said", cell: (p) => <span className="line-clamp-2 whitespace-normal wrap-anywhere">{p.benefit || "Not said"}</span>, width: 250 },
    { id: "bk", label: "Benefit", text: sayBenefit, width: 190, order: "text", hidden: true },
    ...COMMON,
  ],
};

const SAID: Record<PostKind, { what: string; none: string; empty: string }> = {
  blocked: { what: "What AI agents could not do here.", none: "No agent has reported anything", empty: "When an agent cannot do something here, it can report it. Its reports are shown here." },
  improvement: { what: "What AI agents propose, so that they work faster or can do more.", none: "No agent has proposed anything", empty: "Agents are asked to propose something at the end of a longer piece of work." },
};

/** Nothing was refused, which is only worth a word where something was reported. */
const sayAccepted = ({ reports }: FeedbackWeek) => (reports.blocked + reports.improvement > 0 ? ", and every report was accepted." : ".");

/** What the last 7 days brought, and why some of it was not taken. */
function Intro({ kind, week, go }: { kind: PostKind; week?: FeedbackWeek; go: Go }) {
  const [why, setWhy] = useState(false);
  if (!week) return SAID[kind].what;
  const { not_accepted: refused } = week;
  return (
    <>
      {SAID[kind].what}{" "}{plural(week.reports[kind], "report")} here in the last 7 days.{" "}
      For both parts together, agents were <InnerLink inText to={ASKED} go={go}>asked {plural(week.asked, "time")}</InnerLink>
      {refused === 0 ? sayAccepted(week) : <>, and <Button type="button" variant="link" size="text" aria-expanded={why} onClick={() => setWhy(!why)}>{refused === 1 ? "one report was" : `${sayCount(refused)} reports were`} not accepted</Button>.</>}
      {why && (
        <span className="mt-1 block border-l-2 pl-2.5">
          {week.reasons.map((r) => <span key={r.reason} className="block">{r.name}: {sayCount(r.count)}</span>)}
          <span className="block">What they said is not kept.</span>
        </span>
      )}
    </>
  );
}

interface PickProps {
  value: string;
  onChange: (status: string) => void;
  /** How many there are of each. */
  counts: { value: string; count?: number }[];
}

/** Which status is shown, with how many posts have it. */
function PickStatus({ value, onChange, counts }: PickProps) {
  const phone = useIsMobile();
  const of = (status: string) => counts.find((c) => c.value === status)?.count ?? 0;
  const options = [
    ...STATUSES.map((s) => ({ value: s as string, label: `${STATUS[s].word} ${sayCount(of(s))}` })),
    { value: EVERY, label: `All ${sayCount(STATUSES.reduce((n, s) => n + of(s), 0))}` },
  ];
  if (!phone) return <div><SegmentedControl label="Status" value={value} onChange={onChange} options={options.map((o) => ({ ...o, text: o.label }))} /></div>;
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger aria-label="Status" className="w-full"><SelectValue /></SelectTrigger>
      <SelectContent>{options.map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}</SelectContent>
    </Select>
  );
}

function Undelivered({ n, onShow }: { n: number; onShow: () => void }) {
  if (n === 0) return null;
  return (
    <p className="flex flex-wrap items-center gap-x-2">
      <span className="inline-flex items-center gap-1 text-destructive"><CircleX aria-hidden className="size-3.5" />{n === 1 ? "One post was" : `${sayCount(n)} posts were`} not delivered</span>
      <Button type="button" variant="link" className="min-w-11 px-0" onClick={onShow}>{n === 1 ? "Show it" : "Show them"}</Button>
    </p>
  );
}

const only = (filters: ListState["filters"]): ListState => ({ ...EMPTY_LIST, filters });

function filtersOf(kind: PostKind, choices: ReturnType<typeof usePosts>["choices"]): ListFilter[] {
  return [
    { id: "tool", label: "Tool", options: choices("tool") },
    { id: "persona", label: "Persona", options: choices("persona") },
    { id: "del", label: "Delivery", options: choices("del") },
    ...(kind === "improvement" ? [{ id: "bk", label: "Benefit", options: choices("bk") }] : []),
  ];
}

/** Posts that did not reach a channel are said until they are what is shown. */
const undeliveredOf = ({ filters }: ListState, n = 0) => (filters.del?.length ? 0 : n);

/** What an empty list says. Where another status has some, it is only this one that has none. */
function nothing(kind: PostKind, status: ReturnType<typeof statusOf>, counts: PickProps["counts"], onAll: () => void) {
  const all = counts.reduce((n, c) => n + (c.count ?? 0), 0);
  if (status === EVERY || all === 0) return { emptyTitle: SAID[kind].none, empty: SAID[kind].empty };
  return { emptyTitle: `Nothing is ${STATUS[status].word.toLowerCase()}`, empty: <Button type="button" onClick={onAll}>Show all {sayCount(all)}</Button> };
}

const lineOf = (p: Post) => [plural(p.report_count, "report"), <StatusCell key="st" p={p} />, p.kind === "improvement" && p.benefit ? p.benefit : `Last ${sayWhen(new Date(p.last_reported_at))}`];

/** The posts of one kind, the most reported first (#3498, #3499). */
export function PostsTab({ kind, week, currentPath, onNavigate }: { kind: PostKind; week?: FeedbackWeek; currentPath: string; onNavigate: Go }) {
  const [chosen, setChosen] = useListAddress(currentPath, onNavigate);
  const status = statusOf(chosen);
  const list = usePosts(askedOf(chosen, kind));
  const selection = useSelection(list.rows, (p) => p.id);
  const marking = useMarking({ after: selection.clear });
  const state: ListState = { ...chosen, filters: { ...chosen.filters, st: [status] } };
  const onState = (next: ListState) => setChosen(plain(next));
  const show = (st: string) => { selection.clear(); onState({ ...state, page: 1, filters: { ...state.filters, st: [st] } }); };
  const counts = list.choices("st");

  return (
    <>
      <ListPage
        {...list}
        all={undefined}
        within="tab"
        title={LISTS[kind].name}
        holds="The posts"
        nouns={["post", "posts"]}
        icon={MessageSquare}
        intro={<Intro kind={kind} week={week} go={onNavigate} />}
        state={state}
        onState={onState}
        startSort={{ key: "cnt", dir: "desc" }}
        nameLabel="Post"
        nameSorts={false}
        ranked={false}
        partFilter="st"
        parts={(list.all ?? 0) > 0 && counts.length > 0 && <PickStatus value={status} onChange={show} counts={counts} />}
        notes={<Undelivered n={undeliveredOf(state, week?.undelivered[kind])} onShow={() => onState(only({ st: [EVERY], del: ["failed"] }))} />}
        columns={COLUMNS[kind]}
        rowOf={(p) => {
          const to = postPath(p.id, kind, state);
          return { id: p.id, name: titleOf(p), under: secondOf(p), href: inBase(to), onOpen: () => onNavigate(to), line: lineOf(p), actions: [marking.actionsFor([p])] };
        }}
        filters={filtersOf(kind, list.choices)}
        searchLabel="Search posts"
        selection={{ ids: selection.ids, onChange: selection.onChange, max: MOST, running: marking.busy ? "Saving…" : undefined, actions: [marking.actionsFor(selection.items)] }}
        {...nothing(kind, status, counts, () => show(EVERY))}
      />
      {marking.sheet}
    </>
  );
}
