import { IdCard, Lightbulb, MessageSquare, Users } from "lucide-react";

import { useAsked, type Asked } from "@/api/admin/hooks/platformFeedback";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Card } from "@/components/ui/card";
import { Figure, Figures } from "@/components/ui/figure";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { formatCount } from "@/lib/chart";
import { inBase } from "@/lib/inApp";
import { personaPage } from "@/lib/peopleWords";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayCount } from "@/lib/values";
import { reportedBy, type Go } from "./words";

const PERIODS = ["7", "30", "90"] as const;
type Period = (typeof PERIODS)[number];

/** Why an agent is asked: how wide the column is, what it is called, and what it means. */
const WHY = [
  ["refusal", 104, "After a refusal", "A tool refused something for the second time in a session, or later"],
  ["missing", 136, "Something is missing", "The agent used a tool, a parameter or an action that does not exist"],
  ["gate", 138, "Automation not saved", "A check refused the automation and asked for another design"],
  ["pattern", 118, "Roundabout work", "The agent repeated calls, read page after page, or worked around something"],
] as const;

const number = (id: "refusal" | "missing" | "gate" | "pattern" | "all" | "reports", label: string, width: number): ListColumn<Asked> => ({ id, label, text: (r) => sayCount(r[id]), width, order: "amount", number: true });

const COLUMNS: ListColumn<Asked>[] = [
  ...WHY.map(([id, width, label]) => number(id, label, width)),
  { ...number("all", "All", 62), cell: (r) => <b className="font-semibold">{sayCount(r.all)}</b> },
  { ...number("reports", "Reports", 80), cell: (r) => <b className="font-semibold">{sayCount(r.reports)}</b> },
  { id: "per_100", label: "Per 100 times asked", text: (r) => (r.per_100 === undefined ? "Not asked" : sayCount(r.per_100)), width: 148, order: "amount", number: true },
];

function rowOf(r: Asked, go: Go): ListRow {
  const known = r.persona !== "" && !r.persona.includes("+");
  const page = personaPage(r.persona);
  const reason = r.persona === "" ? "The persona was not recorded" : r.reports === 0 ? "It reported nothing in this time" : undefined;
  return {
    id: r.id,
    name: r.title || "Unknown",
    href: known ? inBase(page) : undefined,
    onOpen: known ? () => go(page) : undefined,
    line: [`Asked ${plural(r.all, "time")}, ${plural(r.reports, "report")}`, ...WHY.filter(([id]) => r[id] > 0).map(([id, , label]) => `${label}: ${sayCount(r[id])}`)],
    actions: [
      known ? [{ id: "persona", label: "Open the persona", icon: IdCard, onSelect: () => go(page) }] : [],
      [
        { id: "blocked", label: "Show what blocked its agents", icon: MessageSquare, reason, onSelect: () => go(reportedBy("blocked", r.persona)) },
        { id: "proposed", label: "Show what its agents proposed", icon: Lightbulb, reason, onSelect: () => go(reportedBy("improvement", r.persona)) },
      ],
    ],
  };
}

/** What the columns mean. */
function Meaning() {
  return (
    <Card className="grid grid-cols-[minmax(0,1fr)] gap-2 px-3.5 py-3">
      <h2 className="font-semibold">When an agent is asked</h2>
      <dl className="grid gap-2">
        {WHY.map(([id, , label, means]) => <div key={id} className="grid gap-x-4 md:grid-cols-[11rem_minmax(0,1fr)]"><dt className="font-medium">{label}</dt><dd>{means}</dd></div>)}
      </dl>
      <p className="text-muted-foreground">Every agent is also told at the start of a session that it can report. That is not counted here, so there can be more reports than times asked. Repeats of a post are counted too.</p>
    </Card>
  );
}

const readPeriod = (path: string): Period => {
  const days = new URLSearchParams(path.split("?")[1]).get("days");
  return PERIODS.find((p) => p === days) ?? "7";
};

function withPeriod(path: string, days: Period): string {
  const [route = "", search = ""] = path.split("?");
  const q = new URLSearchParams(search);
  q.delete("page");
  if (days === "7") q.delete("days");
  else q.set("days", days);
  const text = q.toString();
  return text ? `${route}?${text}` : route;
}

/** How often agents are asked to report a problem, and whether they do (#3500). */
export function AskedTab({ currentPath, onNavigate }: { currentPath: string; onNavigate: Go }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const days = readPeriod(currentPath);
  const list = useAsked(Number(days), state);
  const { sums, before } = list.query.data ?? {};
  const figure = (id: "asked" | "reports", label: string) => <Figure label={label} value={sums![id]} before={before?.[id]} format={formatCount} words={[`more than in the ${days} days before`, `less than in the ${days} days before`]} />;
  return (
    <>
      <ListPage
        {...list}
        within="tab"
        title="How often asked"
        nouns={["persona", "personas"]}
        icon={Users}
        intro="When an agent runs into a problem, the portal asks it to report that. Here you see how often it asks, and how much is reported. Automations are never asked."
        parts={(
          <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-3">
            <SegmentedControl label="Time" value={days} onChange={(d) => onNavigate(withPeriod(currentPath, d), { replace: true })} options={PERIODS.map((p) => ({ value: p, label: `${p} days`, text: `${p} days` }))} />
            {sums && sums.asked + sums.reports > 0 && <Figures className="w-full">{figure("asked", "Times asked")}{figure("reports", "Reports")}</Figures>}
          </div>
        )}
        state={state}
        onState={onState}
        startSort={{ key: "all", dir: "desc" }}
        nameLabel="Persona"
        ranked={false}
        columns={COLUMNS}
        rowOf={(r) => rowOf(r, onNavigate)}
        wraps
        searchLabel="Search personas"
        emptyTitle={`No agent was asked in the last ${days} days`}
        empty="An agent is asked when a tool refuses something, when something does not exist, or when its work goes in circles."
      />
      <Meaning />
    </>
  );
}
