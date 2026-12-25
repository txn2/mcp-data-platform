import * as React from "react";
import { Search } from "lucide-react";

import { useUserUse, type Decider, type UseLine, type UserPage } from "@/api/admin/hooks/users";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { listed } from "@/lib/peopleWords";
import { byPart, levelName, partName } from "@/lib/portalParts";
import { sayCount } from "@/lib/values";
import { Few } from "@/pages/connections/parts";
import { nothingText } from "./UserCards";

const quoted = (all: Decider[]) => listed(all.map((p) => `“${p.display_name}”`));

/** "By “Finance”, rule trino_*" */
function sayBy(by: Decider[]): string {
  const rules = new Set(by.map((p) => p.rule));
  if (rules.size > 1) return `By ${by.map((p) => `“${p.display_name}”${p.rule ? `, rule ${p.rule}` : ""}`).join(", and ")}`;
  return `By ${quoted(by)}${by[0]?.rule ? `, rule ${by[0].rule}` : ""}`;
}

/** Why no persona allows it. A rule that denies has to be taken away, and a missing one added. */
function sayNot(line: UseLine): string {
  if (line.not.some((n) => n.why === "external")) return "External people have no tools and no connections";
  if (line.not.some((n) => n.why === "off")) return line.not.length === 1 ? `Closed in ${quoted(line.not)}` : "Closed in all their personas";
  const denied = new Map<string, Decider[]>();
  for (const n of line.not.filter((x) => x.why === "denies")) denied.set(n.rule ?? "", [...(denied.get(n.rule ?? "") ?? []), n]);
  const none = line.not.filter((n) => n.why === "no_rule");
  return [
    ...[...denied].map(([rule, by]) => `${quoted(by)} ${by.length === 1 ? "denies" : "deny"} it${rule && ` with the rule ${rule}`}`),
    none.length > 0 && `${quoted(none)} ${none.length === 1 ? "has" : "have"} no rule for it`,
  ].filter(Boolean).join(". ");
}

/** Where one persona has the tool and another the connection, neither is enough. */
function saySplit({ tool_by: tool = [], connection, connection_by: other }: UseLine): string {
  const allows = `${quoted(tool)} ${tool.length === 1 ? "allows" : "allow"}`;
  if (!other) return `${allows} it, but no persona allows ${connection ? `the connection ${connection}` : "a connection for it"}`;
  return `${allows} the tool${tool[0]?.rule ? ` with the rule ${tool[0].rule}` : ""}, and “${other.display_name}” the connection ${connection}${other.rule ? ` with the rule ${other.rule}` : ""}. One persona must allow both`;
}

/** Why somebody can use one thing, or cannot. */
export function whyOf(line: UseLine, nothing = ""): string {
  if (line.can) return sayBy(line.by);
  if (nothing) return nothing;
  return line.tool_by?.length ? saySplit(line) : sayNot(line);
}

const GROUPS = [["tools", "Tools"], ["connections", "Connections"], ["portal", "In the portal"]] as const;
type Group = (typeof GROUPS)[number][0];
type Which = "all" | "yes" | "no";
const WHICH: { value: Which; label: string; text: string }[] = [{ value: "all", label: "Everything", text: "All" }, { value: "yes", label: "What they can use", text: "Can use" }, { value: "no", label: "What they cannot use", text: "Cannot use" }];

const titleOf = (group: Group, line: UseLine) => (group === "portal" ? partName(line.name) : line.title);
const underOf = (group: Group, line: UseLine) => {
  if (group === "portal") return line.can ? levelName(line.name, line.level) : "";
  return line.name === line.title ? "" : line.name;
};

function shownOf(lines: UseLine[], group: Group, text: string, which: Which) {
  const fits = (l: UseLine) => `${titleOf(group, l)} ${l.name}`.toLowerCase().includes(text) && (which === "all" || l.can === (which === "yes"));
  const shown = lines.filter(fits);
  return group === "portal" ? shown.sort((a, b) => byPart(a.name, b.name)) : shown;
}

/** Everything there is, whether this user can use it, and why (#3485). */
export function UseTab({ user }: { user: UserPage }) {
  const { data, isError, refetch } = useUserUse(user.email);
  const [text, setText] = React.useState("");
  const [which, setWhich] = React.useState<Which>("all");
  if (isError && !data) return <NotLoaded what="What they can use" onRetry={() => void refetch()} />;
  if (!data) return <Loading />;
  const n = data.personas.length;
  const nothing = n === 0 ? nothingText(user) : "";
  const typed = text.trim().toLowerCase();
  const groups = GROUPS.map(([id, label]) => ({ id, label, lines: shownOf([...data[id]], id, typed, which) })).filter((g) => g.lines.length > 0);
  return (
    <>
      <p>{nothing || (n === 1 ? `“${data.personas[0]!.display_name}” decides what they can use.` : `They have ${n} personas. Each line says which one allows it, and by which rule.`)}</p>
      <div className="flex flex-wrap items-center gap-2">
        <SearchInput aria-label="Search what they can use" placeholder="Search for a tool, a connection or a part of the portal" value={text} onChange={(e) => setText(e.target.value)} className="min-w-0 flex-1 basis-72" />
        <SegmentedControl label="Which" value={which} onChange={setWhich} options={WHICH} />
      </div>
      {groups.length === 0 && <Say icon={Search} title="Nothing matches" actions={<Button type="button" variant="outline" onClick={() => { setText(""); setWhich("all"); }}>Show everything</Button>} />}
      {groups.map((g) => (
        <SectionCard key={`${g.id}${typed && "/found"}`} title={g.label} collapsible defaultOpen={g.id === "tools" || typed !== ""} summary={countOf(g.lines, which)}>
          <p className="text-muted-foreground">{countOf(g.lines, which)}</p>
          <Few items={g.lines} few={25} label={g.label} idOf={(l) => l.name}>{(l) => <Line title={titleOf(g.id, l)} under={underOf(g.id, l)} can={l.can} why={whyOf(l, nothing)} />}</Few>
        </SectionCard>
      ))}
    </>
  );
}

const countOf = (lines: UseLine[], which: Which) => (which === "all" ? `${sayCount(lines.filter((l) => l.can).length)} of ${sayCount(lines.length)}` : sayCount(lines.length));

const Line = ({ title, under, can, why }: { title: string; under: string; can: boolean; why: string }) => (
  <li className="grid gap-x-4 border-b py-1.5 last:border-b-0 md:grid-cols-2">
    <span className="min-w-0 wrap-anywhere"><span className="font-medium">{title}</span>{under && <span className="block text-muted-foreground">{under}</span>}</span>
    <span className="min-w-0 wrap-anywhere"><Status word={can ? "Yes" : "No"} tone={can ? "ok" : "off"} /><span className="block text-muted-foreground">{why}</span></span>
  </li>
);
