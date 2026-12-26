import * as React from "react";
import { Check, ChevronDown, ChevronRight, X } from "lucide-react";

import type { APIRouteRule } from "@/api/admin/types";
import { MethodBadge } from "@/components/patterns/MethodBadge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { RuleChoice } from "@/components/ui/rule-parts";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { decideRoute, isDeny, isOpen, isOwn, modeOf, nameOfOperation, namesOneCall, ownOf, rulesFor, sayRule, type Api, type Mode, type Operation, type Own } from "./apiRules";

const AT_ONCE = 30;
const MORE = 100;
const MODES: { value: Mode; label: string }[] = [{ value: "all", label: "Everything" }, { value: "read", label: "Only reading" }, { value: "rules", label: "By rules" }];
const OWN: { value: Own; label: string }[] = [{ value: "allow", label: "Allow" }, { value: "", label: "No rule" }, { value: "deny", label: "Deny" }];

interface ConnectionProps {
  api: Api;
  /** What the search and the filter leave of its operations. */
  shown: Operation[];
  narrowed: boolean;
  rules: APIRouteRule[];
  /** Left out where nothing can be changed. */
  onMode?: (mode: Mode) => void;
  onOwn?: (o: Operation, own: Own) => void;
  onAdd?: () => void;
}

function sayAllowed(open: number, all: number, mode: Mode): string {
  if (all === 0) return mode === "all" ? "Everything is allowed. Its operations are not known" : "Its operations are not known. The rules still count";
  if (all === 1) return open === 1 ? "Its only operation is allowed" : "Its only operation is closed";
  if (open === 0) return `None of ${sayCount(all)} operations is allowed`;
  return open === all ? `All ${sayCount(all)} operations are allowed` : `${sayCount(open)} of ${sayCount(all)} operations are allowed`;
}

/** One API, what is allowed there, and its operations on demand. */
export function ApiConnection({ api, shown, narrowed, rules, onMode, onOwn, onAdd }: ConnectionProps) {
  const [open, setOpen] = React.useState(narrowed);
  const [most, setMost] = React.useState(AT_ONCE);
  const mode = modeOf(rules, api);
  const allowed = api.operations.filter((o) => isOpen(rules, api.name, o)).length;
  const Fold = open ? ChevronDown : ChevronRight;
  const choose = (next: Mode) => {
    if (next === "rules") setOpen(true);
    onMode!(next);
  };
  return (
    <Card className="gap-0 overflow-hidden py-0">
      <div className="flex flex-wrap items-center gap-x-2 pr-3 max-md:pb-2">
        <Button type="button" variant="ghost" wrap aria-expanded={open} className="min-w-56 flex-1 justify-start gap-2 rounded-none px-3 py-2.5 text-left" onClick={() => setOpen(!open)}>
          <Fold aria-hidden className="text-muted-foreground" />
          <span className="min-w-0 wrap-anywhere"><span className="font-semibold">{api.name}</span><span className="block font-normal text-muted-foreground">{narrowed ? `${plural(shown.length, "operation")} found` : sayAllowed(allowed, api.operations.length, mode)}</span></span>
        </Button>
        {onMode && !narrowed && <RuleChoice label={`What is allowed on ${api.name}`} value={mode} options={MODES} onChange={choose} className="max-md:ml-3" />}
      </div>
      {open && (
        <div className="border-t px-3">
          {api.operations.length === 0 ? (
            <div className="grid justify-items-start gap-2 py-2.5"><p>No API catalog describes this connection, so there is no list to choose from. A rule can still name its paths.</p>{onAdd && <Button type="button" variant="outline" onClick={onAdd}>Add a rule</Button>}</div>
          ) : (
            <ul>{shown.slice(0, most).map((o) => <Row key={`${o.method} ${o.path}`} o={o} api={api} rules={rules} onOwn={onOwn} />)}</ul>
          )}
          {shown.length > most && <Button type="button" variant="link" className="px-0" onClick={() => setMost(most + MORE)}>Show {sayCount(Math.min(MORE, shown.length - most))} more of {sayCount(shown.length)}</Button>}
        </div>
      )}
    </Card>
  );
}

function Row({ o, api, rules, onOwn }: Pick<ConnectionProps, "api" | "rules" | "onOwn"> & { o: Operation }) {
  const name = nameOfOperation(o);
  return (
    <li className="grid items-start gap-x-4 gap-y-1.5 border-b py-2.5 last:border-b-0 md:grid-cols-[minmax(0,1fr)_minmax(0,13rem)_auto]">
      <div className="flex min-w-0 items-start gap-2">
        <MethodBadge method={o.method} />
        <div className="min-w-0 wrap-anywhere"><span className="font-medium">{name}</span>{o.summary && <code className="block font-mono text-xs text-muted-foreground">{o.path}</code>}</div>
      </div>
      <div className="min-w-0 wrap-anywhere"><Why o={o} api={api} rules={rules} /></div>
      {onOwn && <RuleChoice label={`Rule for ${o.method} ${name}`} value={ownOf(rules, api.name, o)} options={OWN} onChange={(own) => onOwn(o, own)} />}
    </li>
  );
}

/** Whether it can be called, and what decides it. */
function Why({ o, api, rules }: { o: Operation; api: Api; rules: APIRouteRule[] }) {
  const { kind, by } = decideRoute(rules, api.name, o);
  const single = (deny: boolean) => rulesFor(rules, api.name).some((r) => isDeny(r) === deny && namesOneCall(r, o));
  const rule = by && !isOwn(by, api.name, o) ? sayRule(by) : "";
  switch (kind) {
    case "open": return <Mark ok word="Allowed" why={`${api.name} has no rules`} />;
    case "allow": return <Mark ok word="Allowed" why={single(true) ? "Except for single calls that a rule denies" : rule} />;
    case "deny": return <Mark word="Denied" why={rule} />;
    default: return <Mark word="Closed" why={single(false) ? "Except for single calls that a rule allows" : "No rule allows it"} />;
  }
}

function Mark({ ok = false, word, why }: { ok?: boolean; word: string; why: string }) {
  const Icon = ok ? Check : X;
  return (
    <>
      <span className="flex items-start gap-1.5 font-medium"><Icon aria-hidden className={cn("mt-0.5 size-3.5 shrink-0", ok ? "text-ok" : "text-destructive")} />{word}</span>
      {why && <span className="block text-muted-foreground">{why}</span>}
    </>
  );
}
