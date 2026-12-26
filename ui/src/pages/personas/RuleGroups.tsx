import * as React from "react";
import { Check, ChevronDown, ChevronRight, TriangleAlert, X } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { RuleChoice } from "@/components/ui/rule-parts";
import { ownRule, type OwnRule } from "@/lib/rule";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { startOf, type Item, type Rules, type State, type What } from "./toolRules";

const AT_ONCE = 30;
export const CHOICES: { value: OwnRule; label: string }[] = [{ value: "allow", label: "Allow" }, { value: "", label: "No rule" }, { value: "deny", label: "Deny" }];

interface GroupsProps {
  what: What;
  /** Everything there is, for the counts. */
  all: Item[];
  /** What the search and the filter leave. */
  shown: Item[];
  /** Something is searched or filtered: the groups are open then. */
  narrowed: boolean;
  rules: Rules;
  state: State;
  external: boolean;
  /** Gives one name or pattern its own rule. Left out where nothing can be changed. */
  onOwn?: (pattern: string, rule: OwnRule) => void;
}

/** The tools or connections by kind, each group folded until it is opened. */
export function RuleGroups(props: GroupsProps) {
  const kinds = [...new Set(props.shown.map((i) => i.kind))];
  return kinds.map((kind) => <Group key={`${props.what} ${kind} ${props.narrowed}`} {...props} items={props.shown.filter((i) => i.kind === kind)} whole={props.all.filter((i) => i.kind === kind)} />);
}

function sayUsable(n: number, all: number): string {
  if (n === 0) return `None of ${sayCount(all)} can be used`;
  return n === all ? `All ${sayCount(all)} can be used` : `${sayCount(n)} of ${sayCount(all)} can be used`;
}

function Group({ items, whole, narrowed, ...props }: GroupsProps & { items: Item[]; whole: Item[] }) {
  const [open, setOpen] = React.useState(narrowed);
  const [every, setEvery] = React.useState(false);
  const { what, state, external } = props;
  const can = external ? 0 : whole.filter((i) => state.usable(what, i)).length;
  const Fold = open ? ChevronDown : ChevronRight;
  return (
    <Card className="gap-0 overflow-hidden py-0">
      <Button type="button" variant="ghost" wrap aria-expanded={open} className="w-full justify-start gap-2 rounded-none px-3 py-2.5 text-left" onClick={() => setOpen(!open)}>
        <Fold aria-hidden className="text-muted-foreground" />
        <span className="min-w-0 wrap-anywhere"><span className="font-semibold">{whole[0]!.kindName}</span> <span className="font-normal text-muted-foreground">{sayUsable(can, whole.length)}</span></span>
      </Button>
      {open && (
        <div className="border-t px-3">
          {!narrowed && <WholeGroup {...props} whole={whole} />}
          <ul>{(every ? items : items.slice(0, AT_ONCE)).map((item) => <Row key={item.id} item={item} {...props} />)}</ul>
          {items.length > AT_ONCE && !every && <Button type="button" variant="link" className="px-0" onClick={() => setEvery(true)}>Show all {sayCount(items.length)}</Button>}
        </div>
      )}
    </Card>
  );
}

/** One rule for the whole group, where its names share a start that no other name has. */
function WholeGroup({ what, all, whole, rules, onOwn }: Pick<GroupsProps, "what" | "all" | "rules" | "onOwn"> & { whole: Item[] }) {
  const start = what === "tools" ? startOf(whole, all) : "";
  if (!start || !onOwn) return null;
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 border-b py-2">
      <span className="text-muted-foreground wrap-anywhere">All that start with <code className="font-mono">{start.slice(0, -1)}</code>, also later ones</span>
      <RuleChoice label={`Rule for ${start}`} value={ownRule(rules[what], start)} options={CHOICES} onChange={(rule) => onOwn(start, rule)} />
    </div>
  );
}

function Row({ item, what, rules, state, external, onOwn }: Omit<GroupsProps, "all" | "shown" | "narrowed"> & { item: Item }) {
  return (
    <li className="grid items-start gap-x-4 gap-y-1.5 border-b py-2.5 last:border-b-0 md:grid-cols-[minmax(0,1fr)_minmax(0,14rem)_auto]">
      <div className="min-w-0 wrap-anywhere">
        <span className="font-medium">{item.title}</span>{item.title !== item.id && <code className="ml-1.5 font-mono text-xs text-muted-foreground">{item.id}</code>}
        {item.about && <span className="line-clamp-2 text-muted-foreground" title={item.about}>{item.about}</span>}
      </div>
      <div className="min-w-0 wrap-anywhere"><Result item={item} what={what} rules={rules} state={state} external={external} /></div>
      {onOwn && <RuleChoice label={`Rule for ${item.title}`} value={ownRule(rules[what], item.id)} options={CHOICES} onChange={(rule) => onOwn(item.id, rule)} />}
    </li>
  );
}

const by = (rule: string, id: string) => (rule === id ? null : <> by <code className="font-mono">{rule}</code></>);

function Result({ item, what, rules, state, external }: Pick<GroupsProps, "what" | "rules" | "state" | "external"> & { item: Item }) {
  if (external) return <span className="text-muted-foreground">Not available to external people</span>;
  const { ok, by: rule } = state.decided(what, item.id);
  if (rule?.effect === "deny") {
    return (
      <>
        <Mark icon={X} className="text-destructive">Denied{by(rule.pattern, item.id)}</Mark>
        {rules[what].some((r) => r.effect === "allow" && r.pattern === item.id) && <span className="block text-muted-foreground">Another rule allows it, but Deny overrides Allow.</span>}
      </>
    );
  }
  if (!ok || !rule) return <span className="text-muted-foreground">No rule allows it</span>;
  if (!state.usable(what, item)) return <Mark icon={TriangleAlert} className="text-warning">{shutText(item)}</Mark>;
  return (
    <>
      <Mark icon={Check} className="text-ok">Allowed{by(rule.pattern, item.id)}</Mark>
      {item.through.length > 1 && <span className="block text-muted-foreground">On {state.openFor(item) === item.through.length ? `all ${item.through.length}` : `${state.openFor(item)} of ${item.through.length}`} connections</span>}
    </>
  );
}

const shutText = (item: Item) => (item.through.length === 1 ? `Allowed, but the connection ${item.through[0]} is not allowed` : "Allowed, but none of its connections is allowed");

function Mark({ icon: Icon, className, children }: { icon: typeof Check; className: string; children: React.ReactNode }) {
  return <span className="flex items-start gap-1.5"><Icon aria-hidden className={cn("mt-0.5 size-3.5 shrink-0", className)} /><span className="min-w-0 font-medium">{children}</span></span>;
}
