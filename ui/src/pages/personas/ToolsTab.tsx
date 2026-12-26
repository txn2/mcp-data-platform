import * as React from "react";
import { ChevronDown } from "lucide-react";

import { useAllTools, usePersonaReport, type PersonaPage } from "@/api/admin/hooks/personaPages";
import type { EffectiveAccess } from "@/api/admin/types";
import type { ToolRow } from "@/api/admin/hooks/tools";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { CLEAR_OF_BAR } from "@/components/ui/rule-parts";
import { Loading, NotLoaded, Note, Say } from "@/components/ui/say";
import { sameRules, type OwnRule, type Rule } from "@/lib/rule";
import { cn } from "@/lib/utils";
import { toast } from "@/lib/toast";
import { listed } from "@/lib/peopleWords";
import { plural, sayCount } from "@/lib/values";
import { Patterns } from "./Patterns";
import { RuleGroups } from "./RuleGroups";
import { SaveBar, usePartDraft } from "./SaveBar";
import { changesOf, hintsOf, itemsOf, KINDS, readRules, stateOf, STARTS, writeRules, type Item, type Items, type Rules, type Start, type State, type What } from "./toolRules";

/** What assistants of these people may use: tools, and the connections that the tools work through (#3481). */
export function ToolsTab({ p }: { p: PersonaPage }) {
  const report = usePersonaReport(p.persona);
  const tools = useAllTools();
  const failed = report.isError || tools.isError;
  // The report is asked again after a save. What was on the page stays until it is here.
  const last = React.useRef<EffectiveAccess>(undefined);
  if (report.data) last.current = report.data;
  if (failed && !last.current) return <NotLoaded what="The tools and connections" still="Nothing was changed. The saved rules still apply." onRetry={() => { void report.refetch(); void tools.refetch(); }} />;
  if (!last.current || !tools.data) return <Loading />;
  return <Rulebook p={p} report={last.current} tools={tools.data} />;
}

const same = (a: Rules, b: Rules) => sameRules(a.tools, b.tools) && sameRules(a.connections, b.connections);

function sayRules(rules: Rule[]): string {
  const of = (effect: Rule["effect"]) => rules.filter((r) => r.effect === effect).map((r) => r.pattern);
  return listed([of("allow").length > 0 && `allow ${of("allow").join(", ")}`, of("deny").length > 0 && `deny ${of("deny").join(", ")}`].filter(Boolean) as string[]) || "No rules";
}

const differ = (was: PersonaPage, theirs: PersonaPage) => {
  const [a, b] = [readRules(was.persona), readRules(theirs.persona)];
  return (["tools", "connections"] as const).filter((what) => !sameRules(a[what], b[what])).map((what) => ({ label: `Rules for ${what}`, theirs: sayRules(b[what]) }));
};

function Rulebook({ p, report, tools }: { p: PersonaPage; report: EffectiveAccess; tools: ToolRow[] }) {
  const [what, setWhat] = React.useState<What>("tools");
  const draft = usePartDraft<Rules>({ p, read: (x) => readRules(x.persona), same, parts: (rules) => ({ rules: writeRules(rules) }), said: "Rules saved. They apply from the next request.", differ });
  const items = React.useMemo(() => itemsOf(report, tools), [report, tools]);
  const rules = draft.value;
  const state = stateOf(rules, items);
  const external = p.for === "external";
  const fixed = external || !p.editable;
  const set = (next: Rule[], of: What = what) => draft.set({ ...rules, [of]: next });
  const own = (pattern: string, effect: OwnRule) => {
    const rest = rules[what].filter((r) => r.pattern !== pattern);
    set(effect ? [...rest, { effect, pattern }] : rest);
  };
  const count = (of: What) => (external ? 0 : items[of].filter((i) => state.usable(of, i)).length);
  return (
    <div className={cn("grid grid-cols-[minmax(0,1fr)] gap-3.5", CLEAR_OF_BAR)}>
      {external
        ? <Note title="External people cannot use tools or connections.">These rules have no effect. They are kept in case you change the persona back to internal.</Note>
        : <p>The tools and connections that assistants with this persona can use. Tools that read or change data also need a connection.</p>}
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3.5 lg:grid-cols-[minmax(0,1fr)_20rem]" inert={draft.saving}>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
          <SegmentedControl<What>
            label="Show"
            value={what}
            onChange={setWhat}
            options={(["tools", "connections"] as const).map((of) => ({ value: of, label: of === "tools" ? "Tools" : "Connections", text: `${of === "tools" ? "Tools" : "Connections"} ${sayCount(count(of))} of ${sayCount(items[of].length)}` }))}
            className="justify-self-start"
          />
          <Listed key={what} what={what} items={items} rules={rules} state={state} external={external} onOwn={fixed ? undefined : own} tools={what === "tools" && !fixed && <StartFrom rules={rules} items={items} state={state} onStart={(next) => set(next, "tools")} />} />
        </div>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
          {!external && <WorthALook state={state} items={items} />}
          <Patterns key={what} what={what} items={items} rules={rules} state={state} onRules={fixed ? undefined : (next) => set(next)} />
        </div>
      </div>
      <SaveBar draft={draft} p={p} changes={changesOf(stateOf(draft.base, items), state, items)} none="The rules change, but no one gains or loses access." failed="The rules could not be saved" />
    </div>
  );
}

/* ---------- the list ---------- */

type Which = "all" | "yes" | "no";

interface ListedProps {
  what: What;
  items: Items;
  rules: Rules;
  state: State;
  external: boolean;
  onOwn?: (pattern: string, effect: OwnRule) => void;
  tools: React.ReactNode;
}

const holdsText = (i: Item, find: string) => [i.title, i.id, i.about, i.kindName].some((t) => t.toLowerCase().includes(find));

function Listed({ what, items, tools, ...props }: ListedProps) {
  const [find, setFind] = React.useState("");
  const [which, setWhich] = React.useState<Which>("all");
  const all = items[what];
  const [one, many] = KINDS[what].word;
  const can = (i: Item) => !props.external && props.state.usable(what, i);
  const text = find.trim().toLowerCase();
  const shown = all.filter((i) => (which === "all" || can(i) === (which === "yes")) && (!text || holdsText(i, text)));
  const n = all.filter(can).length;
  if (all.length === 0) return <Say title={`No ${many} yet`}>{what === "tools" ? "No tools are registered on this server." : "Add them under Admin > Connections."}</Say>;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <SearchInput value={find} onChange={(e) => setFind(e.target.value)} placeholder={`Search ${many}`} aria-label={`Search ${many}`} className="min-w-48 flex-1" />
        <SegmentedControl<Which> label="Filter" value={which} onChange={setWhich} options={[{ value: "all", label: "All", text: "All" }, { value: "yes", label: "Can use", text: `Can use ${sayCount(n)}` }, { value: "no", label: "Cannot use", text: `Cannot use ${sayCount(all.length - n)}` }]} />
        {tools}
      </div>
      {shown.length === 0
        ? <Say title={`No ${one} found`}><Button type="button" variant="outline" onClick={() => { setFind(""); setWhich("all"); }}>Show all</Button></Say>
        : <RuleGroups what={what} all={all} shown={shown} narrowed={text !== "" || which !== "all"} {...props} />}
    </>
  );
}

function WorthALook({ state, items }: { state: State; items: Items }) {
  const hints = hintsOf(state, items);
  if (hints.length === 0) return null;
  return <SectionCard title="Suggestions"><div className="grid gap-2">{hints.map((h) => <Note key={h.title} tone="warn" title={h.title}>{h.text}</Note>)}</div></SectionCard>;
}

/* ---------- where to start ---------- */

function StartFrom({ rules, items, state, onStart }: { rules: Rules; items: Items; state: State; onStart: (rules: Rule[]) => void }) {
  const [asked, setAsked] = React.useState<Start | null>(null);
  const use = (start: Start) => {
    const was = rules.tools;
    onStart(start.rules(items.tools));
    setAsked(null);
    toast({ text: `Rules replaced with the template “${start.label}”. Not saved yet.`, undo: () => onStart(was) });
  };
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild><Button type="button" variant="outline">Use a template…<ChevronDown aria-hidden /></Button></DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-72">
          {STARTS.map((s) => (
            <DropdownMenuItem key={s.id} className="max-md:min-h-11" onSelect={() => (rules.tools.length === 0 ? use(s) : setAsked(s))}>
              <span className="min-w-0 flex-1 wrap-anywhere"><span className="block font-medium">{s.label}</span><span className="block text-xs text-muted-foreground">{s.hint}</span></span>
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      {asked && (
        <ConfirmDialog
          open
          onOpenChange={() => setAsked(null)}
          title="Replace the rules for tools?"
          description={<Replacing start={asked} rules={rules} items={items} state={state} />}
          confirmLabel="Replace"
          cancelLabel="Cancel"
          onConfirm={() => use(asked)}
        />
      )}
    </>
  );
}

function Replacing({ start, rules, items, state }: { start: Start; rules: Rules; items: Items; state: State }) {
  const next = stateOf({ ...rules, tools: start.rules(items.tools) }, items);
  const changes = changesOf(state, next, items);
  return (
    <>
      <p>{plural(rules.tools.length, "rule is", "rules are")} removed and replaced with “{start.label}”: {start.hint}.</p>
      <p className="mt-2">{changes.length > 0 ? `${changes.map((c) => c.text).join(", ")}.` : "This does not change any existing tool."} The change applies after you save.</p>
    </>
  );
}
