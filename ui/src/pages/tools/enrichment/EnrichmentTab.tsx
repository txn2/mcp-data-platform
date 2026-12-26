import { useState } from "react";
import { Database, Plus } from "lucide-react";

import { changeRule, inputOf, useRuleChange, useRules, type EnrichmentRule } from "@/api/admin/hooks/enrichmentRules";
import type { ToolPage } from "@/api/admin/hooks/tools";
import { useName } from "@/api/portal/hooks/names";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { SwitchField } from "@/components/ui/choice-field";
import { Loading, NotLoaded, Note, Say } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { sayCount } from "@/lib/values";
import { nameOf } from "@/pages/connections/enrichment/draft";
import { sayAdds, sayApplies, troubleOf } from "@/pages/connections/enrichment/words";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few } from "@/pages/connections/parts";

type Go = (path: string) => void;

const TITLE = "Data added to the answers";
const SEARCH_FROM = 12;
const FIRST = 25;

const rulesPath = (connection: string, rule: string) => `/admin/connections/mcp/${encodeURIComponent(connection)}/enrichment?rule=${encodeURIComponent(rule)}`;

function sayOn(on: number, all: number): string {
  if (on === all) return all === 1 ? "The rule is on." : `All ${sayCount(all)} rules are on.`;
  if (on > 0) return `${sayCount(on)} of ${sayCount(all)} rules are on.`;
  return all === 1 ? "The rule is off, so nothing is added now." : "All rules are off, so nothing is added now.";
}

function Rule({ rule: r, all, connection, go }: { rule: EnrichmentRule; all: EnrichmentRule[]; connection: string; go: Go }) {
  const change = useRuleChange(connection);
  const by = useName(r.created_by);
  const name = nameOf(r);
  const trouble = troubleOf(r, all, connection);
  const turn = (on: boolean) => change.mutate(() => changeRule(connection, r, { ...inputOf(r), enabled: on }));
  return (
    <li className="grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-3 gap-y-1.5 border-t py-2.5 first:border-t-0">
      <div className="grid gap-1">
        <InnerLink to={rulesPath(connection, r.id)} go={go} className="font-medium">{name}</InnerLink>
        <span className="flex flex-wrap gap-x-5 gap-y-0.5 wrap-anywhere"><span><b>Adds</b> {sayAdds(r)}</span><span><b>When</b> {sayApplies(r)}</span><span><b>Under the name</b> <code className="text-code">{r.merge_strategy.path}</code></span></span>
        {r.created_at && <span className="text-muted-foreground">Created by {by || r.created_by || "somebody"}, <When at={r.created_at} /></span>}
      </div>
      <SwitchField alone label={`${name} is on`} value={r.enabled} busy={change.isPending} onChange={turn} />
      <div className="col-span-full empty:hidden">
        {change.isError && <p role="alert" className="text-destructive">It could not be turned {r.enabled ? "off" : "on"}, so it is still {r.enabled ? "on" : "off"}: {change.error.message}</p>}
        {trouble && <Note tone={trouble.tone} title={trouble.title}>{trouble.text}</Note>}
      </div>
    </li>
  );
}

function List({ rules, all, connection, go }: { rules: EnrichmentRule[]; all: EnrichmentRule[]; connection: string; go: Go }) {
  const [words, setWords] = useState("");
  const find = words.trim().toLowerCase();
  const found = rules.filter((r) => `${nameOf(r)} ${sayAdds(r)} ${r.merge_strategy.path ?? ""}`.toLowerCase().includes(find));
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
      <p>The platform adds your own data to what {connection} answers, before the assistant gets it. {sayOn(rules.filter((r) => r.enabled).length, rules.length)}</p>
      {rules.length > SEARCH_FROM && <SearchInput value={words} onChange={(e) => setWords(e.target.value)} placeholder="Search rules" aria-label="Search rules" />}
      {found.length === 0 && <p className="text-muted-foreground">No rule matches.</p>}
      <Few items={found} few={FIRST} label="Rules" idOf={(r) => r.id}>{(r) => <Rule rule={r} all={all} connection={connection} go={go} />}</Few>
    </div>
  );
}

/** The rules that add own data to the answers of a tool of a connected server (#3444). */
export function EnrichmentTab({ tool, onNavigate: go }: { tool: ToolPage; onNavigate: Go }) {
  const { name, connection } = tool;
  // Without a database there is nowhere to keep a rule.
  const { data, isError, refetch } = useRules(connection, !tool.read_only);
  const rules = data?.filter((r) => r.tool_name === name) ?? [];
  const add = (main: boolean) => <Button type="button" variant={main ? "default" : "outline"} onClick={() => go(rulesPath(connection, "new"))}><Plus aria-hidden />Add a rule</Button>;
  if (tool.read_only) return <SectionCard title={TITLE}><Say small icon={Database} title="There are no rules on this server">Rules are stored in the database, and this server has none. Assistants get the answers as the connection sends them.</Say></SectionCard>;
  if (!data) return <SectionCard title={TITLE}>{isError ? <NotLoaded small what="The rules" onRetry={() => void refetch()} /> : <Loading />}</SectionCard>;
  if (rules.length === 0) return <SectionCard title={TITLE}><Say small icon={Database} title="Nothing is added to the answers of this tool" actions={add(true)}>Assistants get the answer as {connection} sends it. A rule can add your own data to it, for example the sales of an account.</Say></SectionCard>;
  return <SectionCard title={TITLE} action={add(false)}><List rules={rules} all={data} connection={connection} go={go} /></SectionCard>;
}
