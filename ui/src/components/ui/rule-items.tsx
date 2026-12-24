import * as React from "react";

import { finds } from "@/lib/picker";
import { decide, ownRule, type Decision, type OwnRule, type Rule, type RuleHits, type RuleItem, type RuleKind } from "@/lib/rule";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { boxClass } from "./field";
import { Marked } from "./picker-item";
import { CARD, MINOR, RuleChoice, RuleHeading, RuleSign } from "./rule-parts";

const FIRST = 40;
const MORE = 60;

type Shown = "all" | "yes" | "no";

interface Row extends Decision {
  item: RuleItem;
}

/** Which rule decided. The state itself stands in front of it. */
function Why({ kind, row, shut }: { kind: RuleKind; row: Row; shut?: string }) {
  if (shut) return <>. {shut}</>;
  if (!row.by) return kind.open ? null : <>. No rule allows it</>;
  const own = row.by.pattern === row.item.id;
  if (own) return <>. {kind.open ? "Has its own rule" : `${row.ok ? "Allowed" : "Denied"} by its own rule`}</>;
  return <>. {kind.open ? "By" : `${row.ok ? "Allowed" : "Denied"} by`} <code className="font-mono">{row.by.pattern}</code></>;
}

const OWN: { value: OwnRule; label: string }[] = [{ value: "allow", label: "Allow" }, { value: "", label: "No rule" }, { value: "deny", label: "Deny" }];
const LEFT: { value: OwnRule; label: string }[] = [{ value: "", label: "Read" }, { value: "deny", label: "Leave out" }];

interface LineProps {
  kind: RuleKind;
  row: Row;
  rules: Rule[];
  typed: string;
  shut?: string;
  onOwn?: (item: RuleItem, effect: OwnRule) => void;
}

function Line({ kind, row, rules, typed, shut, onOwn }: LineProps) {
  const { item, ok } = row;
  const closed = ok ? "" : "deny";
  return (
    <li tabIndex={-1} data-item className="flex flex-wrap items-start gap-2 py-2 outline-none md:flex-nowrap">
      <RuleSign ok={ok} />
      <div className="min-w-0 flex-1 wrap-anywhere max-md:basis-[calc(100%-1.5rem)]">
        <span className="font-mono text-code"><Marked text={item.id} typed={typed} /></span>
        {item.detail && <div className={MINOR}><Marked text={item.detail} typed={typed} starts /></div>}
        <div className={MINOR}>{ok ? kind.yes : kind.no}<Why kind={kind} row={row} shut={shut} /></div>
      </div>
      {onOwn && (
        <RuleChoice
          className="max-md:ml-5.5"
          label={`Rule for ${item.id}`}
          value={kind.open ? closed : ownRule(rules, item.id)}
          options={kind.open ? LEFT : OWN}
          onChange={(effect) => onOwn(item, effect)}
        />
      )}
    </li>
  );
}

/** Rows that follow each other in one group, under its name. A search has no groups. */
function groupsOf(rows: Row[], searching: boolean): { name: string; rows: Row[] }[] {
  const groups: { name: string; rows: Row[] }[] = [];
  for (const row of rows) {
    const name = searching ? "" : (row.item.group ?? "");
    const last = groups[groups.length - 1];
    if (last?.name === name) last.rows.push(row);
    else groups.push({ name, rows: [row] });
  }
  return groups;
}

function useLookUp(kind: RuleKind, hits: RuleHits[], items: RuleItem[], shut?: string) {
  const [text, setText] = React.useState("");
  const [show, setShow] = React.useState<Shown>("all");
  const [limit, setLimit] = React.useState(FIRST);
  // An item stays in sight after its own rule changed, though the filter no longer has it.
  const [stay, setStay] = React.useState("");
  const again = () => {
    setLimit(FIRST);
    setStay("");
  };
  const rows = React.useMemo(() => items.map((item): Row => (shut ? { item, ok: false } : { item, ...decide(kind, hits, item.id) })), [kind, hits, items, shut]);
  const found = rows.filter(({ item, ok }) => item.id === stay || ((show === "all" || (show === "yes") === ok) && finds({ id: item.id, name: item.id, detail: item.detail }, text)));
  return {
    text,
    show,
    found,
    limit,
    setStay,
    look: (next: string) => { setText(next); again(); },
    pick: (next: Shown) => { setShow(next); again(); },
    more: () => setLimit((n) => n + MORE),
  };
}

function Nothing({ kind, text, show, onAll }: { kind: RuleKind; text: string; show: Shown; onAll: () => void }) {
  return (
    <div className="flex flex-wrap items-center gap-x-2 py-3 text-muted-foreground">
      <p role="status" className="wrap-anywhere">{text.trim() ? `No ${kind.word[0]} matches “${text.trim().slice(0, 60)}”${show === "all" ? "" : " in this list"}.` : "None."}</p>
      {show !== "all" && <Button type="button" variant="link" className="px-0" onClick={onAll}>Show all</Button>}
    </div>
  );
}

interface Props {
  kind: RuleKind;
  hits: RuleHits[];
  rules: Rule[];
  items: RuleItem[];
  /** Why everything is closed, whatever the rules say. */
  shut?: string;
  /** Left out where the rules can only be read. */
  onOwn?: (item: RuleItem, effect: OwnRule) => void;
}

/** Every item, whether it is open, and the rule that decided. */
export function RuleItems({ kind, hits, rules, items, shut, onOwn }: Props) {
  const look = useLookUp(kind, hits, items, shut);
  const box = React.useRef<HTMLDivElement>(null);
  const search = React.useRef<HTMLInputElement>(null);
  const shown = look.found.slice(0, look.limit);
  const left = look.found.length - shown.length;
  const more = () => {
    const at = shown.length;
    look.more();
    requestAnimationFrame(() => box.current?.querySelectorAll<HTMLElement>("[data-item]")[at]?.focus());
  };
  const own = onOwn && ((item: RuleItem, effect: OwnRule) => { look.setStay(item.id); onOwn(item, effect); });
  const filters: { value: Shown; label: string }[] = [{ value: "all", label: "All" }, { value: "yes", label: kind.yes }, { value: "no", label: kind.no }];
  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <RuleHeading>{`Every ${kind.word[0]}`}</RuleHeading>
      <div className="flex flex-wrap gap-2">
        <input
          ref={search}
          type="search"
          className={cn(boxClass, "w-auto flex-[1_1_12.5rem]")}
          aria-label={`Look up a ${kind.word[0]}`}
          placeholder={`Look up a ${kind.word[0]}`}
          value={look.text}
          onChange={(e) => look.look(e.target.value)}
          onKeyDown={(e) => { if (e.key === "Enter") e.preventDefault(); }}
        />
        <RuleChoice label="Show" value={look.show} options={filters} onChange={look.pick} />
      </div>
      <div ref={box} className={CARD}>
        {groupsOf(shown, look.text.trim() !== "").map((g, i) => (
          <React.Fragment key={`${i}-${g.name}`}>
            {g.name && <h4 className={cn(MINOR, "pt-2.5 font-semibold", i > 0 && "border-t")}>{g.name}</h4>}
            <ul aria-label={g.name || `Every ${kind.word[0]}`} className="divide-y">
              {g.rows.map((row) => <Line key={row.item.id} kind={kind} row={row} rules={rules} typed={look.text} shut={shut} onOwn={own} />)}
            </ul>
          </React.Fragment>
        ))}
        {!shown.length && <Nothing kind={kind} text={look.text} show={look.show} onAll={() => { look.pick("all"); search.current?.focus(); }} />}
        {left > 0 && <div className="py-2"><Button type="button" variant="outline" onClick={more}>Show {Math.min(MORE, left)} more of {left.toLocaleString("en-US")}</Button></div>}
      </div>
    </section>
  );
}
