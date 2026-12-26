import * as React from "react";
import { Pencil, Plug, Plus, Search, Trash2 } from "lucide-react";

import { useAPIRouteConnections } from "@/api/admin/hooks";
import { usePersonaReport, type PersonaPage } from "@/api/admin/hooks/personaPages";
import type { APIRouteConnection, APIRouteRule, EffectiveAccess } from "@/api/admin/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { CLEAR_OF_BAR } from "@/components/ui/rule-parts";
import { Loading, NotLoaded, Note, Say } from "@/components/ui/say";
import { personaPage } from "@/lib/peopleWords";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few, withCount } from "@/pages/connections/parts";
import { ApiConnection } from "./ApiConnection";
import { ApiRuleSheet } from "./ApiRuleSheet";
import { allowRest, apiOf, isFor, isOpen, isShut, modeOf, nameOfOperation, routeChanges, ruleKey, rulesFor, sameApiRules, sayReach, sayRule, widerRule, withMode, withOperation, type Api, type Mode, type Operation, type Own } from "./apiRules";
import { SaveBar, usePartDraft } from "./SaveBar";

type Go = (path: string) => void;
const INVOKE = { api: ["api_invoke_endpoint", "api_export"], graphql: ["graphql_query", "graphql_export"] };
const NOT_YET = "Not saved yet.";

/** Which operations of the APIs the assistants of these people may call (#3482). */
export function ApiTab({ p, go }: { p: PersonaPage; go: Go }) {
  const routes = useAPIRouteConnections();
  const report = usePersonaReport(p.persona);
  const last = React.useRef<EffectiveAccess>(undefined);
  if (report.data) last.current = report.data;
  if ((routes.isError && !routes.data) || (report.isError && !last.current)) return <NotLoaded what="The API operations" still="Nothing was changed. The saved rules still apply." onRetry={() => { void routes.refetch(); void report.refetch(); }} />;
  if (!routes.data || !last.current) return <Loading />;
  return <Rulebook p={p} connections={routes.data.connections} report={last.current} go={go} />;
}

const read = (p: PersonaPage) => p.persona.api_routes ?? [];
const differ = (was: PersonaPage, theirs: PersonaPage) => (sameApiRules(read(was), read(theirs)) ? [] : [{ label: "Rules", theirs: read(theirs).map((r) => `${r.connection}: ${sayRule(r)}`).join("; ") || "None" }]);

type Doing = { what: "rule"; rule?: APIRouteRule; connection?: string } | { what: "first"; api: Api; o: Operation } | { what: "mode"; api: Api; mode: "all" | "read" } | null;

/** The rules on the page, and everything a person can do to them. What needs an answer first is asked. */
function useRulebook(p: PersonaPage, apis: Api[]) {
  const draft = usePartDraft<APIRouteRule[]>({ p, read, same: sameApiRules, parts: (rules) => ({ api_routes: rules }), said: "Rules saved. They apply from the next request.", differ });
  const [doing, setDoing] = React.useState<Doing>(null);
  const rules = draft.value;
  /** Changes the rules and says so, with the way back. */
  const change = (next: APIRouteRule[], said?: string) => {
    draft.set(next);
    setDoing(null);
    if (said) toast({ text: `${said} ${NOT_YET}`, undo: () => draft.set(rules) });
  };
  const toMode = (api: Api, mode: Mode) => {
    if (mode === "rules") return api.operations.length ? toast({ text: "Choose Allow or Deny next to an operation, or add a rule" }) : setDoing({ what: "rule", connection: api.name });
    const wide = widerRule(rules, api);
    if (wide) return toast({ text: `A rule for ${wide.connection} also covers this API. Change that rule first.` });
    return modeOf(rules, api) === "rules" ? setDoing({ what: "mode", api, mode }) : change(withMode(rules, api, mode));
  };
  const toOwn = (api: Api, o: Operation, own: Own) => {
    if (own === "allow" && rulesFor(rules, api.name).length === 0 && api.operations.length > 1) return setDoing({ what: "first", api, o });
    return change(withOperation(rules, api, o, own));
  };
  const remove = (rule: APIRouteRule) => {
    const rest = rules.filter((r) => r !== rule);
    const opened = apis.filter((a) => isFor(rule, a.name) && rulesFor(rest, a.name).length === 0);
    change(rest, `The rule was removed.${sayOpened(opened)}`);
  };
  const allowTheRest = (shut: Api[]) => change(allowRest(rules, shut), "Everything else is allowed.");
  return { draft, rules, doing, setDoing, change, toMode, toOwn, remove, allowTheRest };
}
type Book = ReturnType<typeof useRulebook>;

function Rulebook({ p, connections, report, go }: { p: PersonaPage; connections: APIRouteConnection[]; report: EffectiveAccess; go: Go }) {
  const allowed = new Set(report.connections.items.filter((c) => c.decision === "allow").map((c) => c.name));
  const apis = connections.filter((c) => allowed.has(c.name)).map(apiOf);
  const off = connections.filter((c) => !allowed.has(c.name)).map((c) => c.name);
  const book = useRulebook(p, apis);
  const { draft, rules, setDoing } = book;
  const fixed = p.for === "external" || !p.editable;
  const acts = fixed ? {} : { onFix: book.allowTheRest, onMode: book.toMode, onOwn: book.toOwn, onAdd: (connection: string) => setDoing({ what: "rule", connection }) };
  return (
    <div className={cn("grid grid-cols-[minmax(0,1fr)] gap-3.5", CLEAR_OF_BAR)}>
      <Gate p={p} report={report} apis={apis} go={go} />
      <p>The API and GraphQL operations that assistants with this persona can call.</p>
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3.5 lg:grid-cols-[minmax(0,1fr)_20rem]" inert={draft.saving}>
        {apis.length === 0 ? <NoApi p={p} off={off} go={go} /> : <div className="grid grid-cols-[minmax(0,1fr)] gap-3"><Listed apis={apis} rules={rules} {...acts} /><NotListed off={off} /></div>}
        <Rules rules={rules} apis={apis} off={off} onAdd={fixed ? undefined : () => setDoing({ what: "rule" })} onChange={(rule) => setDoing({ what: "rule", rule })} onRemove={book.remove} />
      </div>
      <SaveBar draft={draft} p={p} changes={routeChanges(apis, draft.base, rules)} none="The rules change, but no known operation is allowed or blocked." failed="The rules could not be saved" />
      <Asked book={book} apis={apis} off={off} />
    </div>
  );
}

function Asked({ book: { doing, rules, change, setDoing }, apis, off }: { book: Book; apis: Api[]; off: string[] }) {
  const close = () => setDoing(null);
  switch (doing?.what) {
    case "rule": return <ApiRuleSheet apis={apis} off={off} rules={rules} rule={doing.rule} connection={doing.connection} onClose={close} onRules={(next) => change(next)} />;
    case "first": return <OnlyThis {...doing} onClose={close} onYes={() => change(withOperation(rules, doing.api, doing.o, "allow"))} />;
    case "mode": return <Replace {...doing} rules={rules} onClose={close} onYes={(next) => change(next, `The rules for ${doing.api.name} were replaced.`)} />;
    default: return null;
  }
}

function NotListed({ off }: { off: string[] }) {
  if (off.length === 0) return null;
  return <p className="text-muted-foreground wrap-anywhere">Not shown, because the persona cannot use {off.length === 1 ? "it" : "them"}: {off.slice(0, 6).join(", ")}{off.length > 6 && ` and ${sayCount(off.length - 6)} more`}.</p>;
}

function sayOpened(opened: Api[]): string {
  if (opened.length === 0) return "";
  return opened.length === 1 ? ` ${opened[0]!.name} no longer has rules, so all of its operations are allowed.` : ` ${sayCount(opened.length)} APIs no longer have rules, so all of their operations are allowed.`;
}

/* ---------- what stands in the way ---------- */

function Gate({ p, report, apis, go }: { p: PersonaPage; report: EffectiveAccess; apis: Api[]; go: Go }) {
  if (p.for === "external") return <Note title="External people cannot call APIs.">These rules have no effect. They are kept in case you change the persona back to internal.</Note>;
  const can = new Set(report.tools.items.filter((t) => t.decision === "allow").map((t) => t.name));
  const kinds = (["api", "graphql"] as const).filter((k) => apis.some((a) => a.graphql === (k === "graphql")));
  const missing = kinds.filter((k) => !INVOKE[k].some((t) => can.has(t)));
  if (missing.length === 0) return null;
  const what = missing[0] === "api" ? "the APIs" : "the GraphQL services";
  return (
    <Note tone="warn" title={`Assistants cannot call ${missing.length === kinds.length ? "any API" : what}.`}>
      The persona does not have the required tool: {missing.map((k) => INVOKE[k][0]).join(" or ")}. The rules still control which operations these people see in the portal. <InnerLink inText to={personaPage(p.name, "tools")} go={go}>Open Tools and connections</InnerLink>
    </Note>
  );
}

function NoApi({ p, off, go }: { p: PersonaPage; off: string[]; go: Go }) {
  if (off.length === 0) return <Say icon={Plug} title="No APIs">This portal has no API or GraphQL connections.</Say>;
  return <Say icon={Plug} title="No APIs" actions={<InnerLink to={personaPage(p.name, "tools")} go={go}>Open Tools and connections</InnerLink>}>This portal has {plural(off.length, "API")}, but the persona cannot use {off.length === 1 ? "it" : "any of them"}.</Say>;
}

/* ---------- the list ---------- */

type Which = "all" | "open" | "closed";

interface ListedProps {
  apis: Api[];
  rules: APIRouteRule[];
  onFix?: (shut: Api[]) => void;
  onMode?: (api: Api, mode: Mode) => void;
  onOwn?: (api: Api, o: Operation, own: Own) => void;
  onAdd?: (connection: string) => void;
}

const holdsWords = (api: Api, o: Operation, words: string[]) => {
  const text = [api.name, o.method, o.path, o.operation_id, nameOfOperation(o), ...(o.tags ?? [])].join(" ").toLowerCase();
  return words.every((w) => text.includes(w));
};

function Listed({ apis, rules, onFix, onMode, onOwn, onAdd }: ListedProps) {
  const [find, setFind] = React.useState("");
  const [which, setWhich] = React.useState<Which>("all");
  const words = find.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const narrowed = words.length > 0 || which !== "all";
  const all = apis.reduce((n, a) => n + a.operations.length, 0);
  const open = apis.reduce((n, a) => n + a.operations.filter((o) => isOpen(rules, a.name, o)).length, 0);
  const shownOf = (a: Api) => a.operations.filter((o) => (which === "all" || isOpen(rules, a.name, o) === (which === "open")) && holdsWords(a, o, words));
  const shown = apis.map((api) => ({ api, operations: shownOf(api) })).filter(({ operations }) => !narrowed || operations.length > 0);
  const shut = apis.filter((a) => isShut(rules, a));
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <SearchInput value={find} onChange={(e) => setFind(e.target.value)} placeholder="Search operations" aria-label="Search operations" className="min-w-48 flex-1" />
        <SegmentedControl<Which> label="Filter" value={which} onChange={setWhich} options={[{ value: "all", label: "All", text: "All" }, { value: "open", label: "Allowed", text: `Allowed ${sayCount(open)}` }, { value: "closed", label: "Blocked", text: `Blocked ${sayCount(all - open)}` }]} />
      </div>
      {shut.length > 0 && (
        <Note tone="warn" title={shut.length === 1 ? `${shut[0]!.name} is blocked.` : `${shut.length} APIs are blocked.`}>
          It has only rules that deny operations. To allow the other operations, add a rule. {onFix && <Button type="button" variant="link" size="text" onClick={() => onFix(shut)}>Allow the others</Button>}
        </Note>
      )}
      {shown.length === 0
        ? <Say icon={Search} title="No operations match" actions={<Button type="button" variant="outline" onClick={() => { setFind(""); setWhich("all"); }}>Show all</Button>} />
        : shown.map(({ api, operations }) => (
          <ApiConnection key={`${api.name} ${narrowed}`} api={api} shown={operations} narrowed={narrowed} rules={rules} onMode={onMode && ((mode) => onMode(api, mode))} onOwn={onOwn && ((o, own) => onOwn(api, o, own))} onAdd={onAdd && (() => onAdd(api.name))} />
        ))}
    </>
  );
}

/* ---------- the rules ---------- */

interface RulesProps {
  rules: APIRouteRule[];
  apis: Api[];
  off: string[];
  onAdd?: () => void;
  onChange: (rule: APIRouteRule) => void;
  onRemove: (rule: APIRouteRule) => void;
}

function Rules({ rules, apis, off, onAdd, onChange, onRemove }: RulesProps) {
  return (
    <SectionCard title={withCount("Rules", rules.length)} action={onAdd && <Button type="button" variant="outline" onClick={onAdd}><Plus aria-hidden />Add rule</Button>}>
      <div className="grid gap-2">
        <p className="text-muted-foreground">An API without rules is fully allowed. As soon as it has a rule, only operations that a rule allows can be called. Deny always overrides Allow.</p>
        {rules.length === 0 && <p>No rules. All operations of the APIs this persona can use are allowed.</p>}
        <Few items={rules} few={8} label="Rules" idOf={ruleKey}>
          {(r) => (
            <li className="flex items-start gap-2 border-b py-1.5 last:border-b-0">
              <div className="min-w-0 flex-1 wrap-anywhere"><span className="font-semibold">{r.connection}</span><span className="block">{sayRule(r)}</span><span className="block text-muted-foreground">{sayReach(r, apis, off)}</span></div>
              {onAdd && <ActionMenu label={`More actions for the rule ${r.connection}, ${sayRule(r)}`} groups={[[{ id: "change", label: "Edit", icon: Pencil, onSelect: () => onChange(r) }]]} destructive={[{ id: "remove", label: "Remove", icon: Trash2, onSelect: () => onRemove(r) }]} />}
            </li>
          )}
        </Few>
      </div>
    </SectionCard>
  );
}

/* ---------- questions ---------- */

function OnlyThis({ api, o, onClose, onYes }: { api: Api; o: Operation; onClose: () => void; onYes: () => void }) {
  const others = api.operations.length - 1;
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title="Allow only this operation?"
      description={<><p>{api.name} has no rules, so all operations are allowed now, including “{nameOfOperation(o)}”.</p><p className="mt-2">If you add a rule for this one, the other {plural(others, "operation")} {others === 1 ? "is" : "are"} blocked.</p></>}
      confirmLabel="Allow only this operation"
      cancelLabel="Cancel"
      onConfirm={onYes}
    />
  );
}

function Replace({ api, mode, rules, onClose, onYes }: { api: Api; mode: "all" | "read"; rules: APIRouteRule[]; onClose: () => void; onYes: (rules: APIRouteRule[]) => void }) {
  const next = withMode(rules, api, mode);
  const changes = routeChanges([api], rules, next);
  const own = rules.filter((r) => r.connection === api.name).length;
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Replace the rules for ${api.name}?`}
      description={<><p>{plural(own, "rule is", "rules are")} removed. {mode === "read" ? "After that, only read operations are allowed." : "After that, all operations are allowed."}</p><p className="mt-2">{changes.length > 0 ? `${changes.map((c) => c.text).join(", ")}.` : "No known operation changes."} The change applies after you save.</p></>}
      confirmLabel="Replace"
      cancelLabel="Cancel"
      onConfirm={() => onYes(next)}
    />
  );
}
