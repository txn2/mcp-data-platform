import { useState } from "react";
import { Copy, Database, Pencil, Plus, Trash2, Wrench } from "lucide-react";

import type { EnrichmentRule } from "@/api/admin/hooks/enrichmentRules";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { SwitchField } from "@/components/ui/choice-field";
import { Note, Say } from "@/components/ui/say";
import { sayCount } from "@/lib/values";
import { InnerLink } from "../InnerLink";
import { Few, withCount } from "../parts";
import { nameOf } from "./draft";
import { bareTool, inOrder, sayAdds, sayApplies, troubleOf } from "./words";

const SEARCH_FROM = 12;
const FEW = 20;

export interface RuleActions {
  onAdd: () => void;
  hrefOf: (id: string) => string;
  go: (path: string) => void;
  onCopy: (r: EnrichmentRule) => void;
  onDelete: (r: EnrichmentRule) => void;
  onTurn: (r: EnrichmentRule, on: boolean) => void;
  /** The rule that is being turned on or off. */
  busy?: string;
}

const AddRule = ({ onAdd, main }: { onAdd: () => void; main?: boolean }) => <Button type="button" variant={main ? "default" : "outline"} onClick={onAdd}><Plus aria-hidden />Add rule</Button>;

function Row({ rule: r, all, connection, hrefOf, go, onCopy, onDelete, onTurn, busy }: RuleActions & { rule: EnrichmentRule; all: EnrichmentRule[]; connection: string }) {
  const name = nameOf(r);
  const trouble = troubleOf(r, all, connection);
  return (
    <li className="border-b py-2.5 last:border-b-0">
      <div className="flex items-start gap-2">
        <div className="grid min-w-0 flex-1 gap-x-3 md:grid-cols-[minmax(0,3fr)_minmax(0,2fr)_minmax(0,1.4fr)]">
          <span className="min-w-0"><InnerLink to={hrefOf(r.id)} go={go} className="font-medium">{name}</InnerLink><span className="block text-muted-foreground wrap-anywhere">{bareTool(connection, r.tool_name)}. {sayApplies(r)}</span></span>
          <span className="wrap-anywhere max-md:text-muted-foreground"><span className="md:hidden">Adds: </span>{sayAdds(r)}</span>
          <span className="wrap-anywhere max-md:text-muted-foreground"><span className="md:hidden">As </span><code className="font-mono text-code">{r.merge_strategy.path}</code></span>
        </div>
        <SwitchField alone label={`${name}: on`} value={r.enabled} onChange={(on) => onTurn(r, on)} reason={busy === r.id ? "Saving…" : undefined} />
        <ActionMenu
          label={`More actions for ${name}`}
          groups={[[
            { id: "change", label: "Edit", icon: Pencil, onSelect: () => go(hrefOf(r.id)) },
            { id: "copy", label: "Duplicate", icon: Copy, onSelect: () => onCopy(r) },
            { id: "tool", label: "Open tool", icon: Wrench, reason: r.tool_missing ? "The tool no longer exists." : undefined, onSelect: () => go(`/admin/tools/${encodeURIComponent(r.tool_name)}`) },
          ]]}
          destructive={[{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => onDelete(r) }]}
        />
      </div>
      {trouble && <Note tone={trouble.tone} title={trouble.title} className="mt-2">{trouble.text}{r.off_reason && <> <InnerLink inText to={hrefOf(r.id)} go={go}>Edit rule</InnerLink></>}</Note>}
    </li>
  );
}

const sayOn = (on: number, all: number) => {
  if (on === all) return all === 1 ? "The rule is on." : `All ${sayCount(all)} rules are on.`;
  return on ? `${sayCount(on)} of ${sayCount(all)} rules are on.` : "All rules are off.";
};

const textOf = (r: EnrichmentRule) => `${nameOf(r)} ${r.tool_name} ${r.merge_strategy.path ?? ""} ${sayAdds(r)}`.toLowerCase();

/** The rules of a connection, those with a trouble first. */
export function RuleList({ rules, connection, ...actions }: RuleActions & { rules: EnrichmentRule[]; connection: string }) {
  const [text, setText] = useState("");
  if (rules.length === 0) return <Say icon={Database} title="No rules yet" actions={<AddRule onAdd={actions.onAdd} main />}>Rules add your own data to the responses of {connection}. For example, a rule can add the name and region of a store when a response contains a store number.</Say>;
  const found = inOrder(rules).filter((r) => textOf(r).includes(text.trim().toLowerCase()));
  return (
    <SectionCard title={withCount("Rules", rules.length)} action={<AddRule onAdd={actions.onAdd} />}>
      <div className="grid gap-2">
        <p className="text-muted-foreground">Rules look up data and add it to the response of a tool before the assistant receives it. {sayOn(rules.filter((r) => r.enabled && !r.tool_missing).length, rules.length)}</p>
        {rules.length > SEARCH_FROM && <SearchInput value={text} onChange={(e) => setText(e.target.value)} placeholder="Search rules" aria-label="Search rules" />}
        {found.length === 0 && <p>No rules match. <Button type="button" variant="link" className="px-0" onClick={() => setText("")}>Clear search</Button></p>}
        <Few items={found} few={FEW} label="Rules" idOf={(r) => r.id}>{(r) => <Row {...actions} rule={r} all={rules} connection={connection} />}</Few>
      </div>
    </SectionCard>
  );
}
