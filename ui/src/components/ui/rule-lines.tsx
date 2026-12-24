import * as React from "react";
import { X } from "lucide-react";

import { countOf, factsOf, isPlain, keyOf, sayItems, type Rule, type RuleFacts, type RuleHits, type RuleItem, type RuleKind } from "@/lib/rule";
import { cn } from "@/lib/utils";
import { Button, IconButton } from "./button";
import { CARD, effectLabel, MINOR, RuleTag } from "./rule-parts";

/** How many are shown before the rest is folded. */
export const FOLD = 8;

function whatItMatches(kind: RuleKind, { pattern }: Rule, { matched, flag }: RuleFacts): string {
  const [only] = matched;
  if (!only || flag === "every") return "";
  if (matched.length === 1 && isPlain(pattern)) return only.detail || `One ${kind.word[0]}`;
  return `${countOf(kind, matched.length)}: ${sayItems(matched, 3)}`;
}

/** After a rule is taken out, the cursor goes to the next one's button, or to the box. */
function useNextLine(list: React.RefObject<HTMLElement | null>, rules: Rule[], empty: () => void) {
  const next = React.useRef<number | null>(null);
  React.useEffect(() => {
    const at = next.current;
    if (at === null) return;
    next.current = null;
    const buttons = list.current?.querySelectorAll<HTMLElement>("[data-rule] button");
    const button = buttons?.[Math.min(at, buttons.length - 1)];
    if (button) button.focus();
    else empty();
  }, [rules, list, empty]);
  return next;
}

interface Props {
  kind: RuleKind;
  hits: RuleHits[];
  items: RuleItem[];
  all: boolean;
  onAll: (all: boolean) => void;
  /** Left out where the rules can only be read. */
  onRemove?: (rule: Rule) => void;
  /** Where the cursor goes when the last one is gone. */
  onEmpty: () => void;
}

/** The rules, each with what it matches now and whether it does anything. */
export function RuleLines({ kind, hits, items, all, onAll, onRemove, onEmpty }: Props) {
  const list = React.useRef<HTMLDivElement>(null);
  const rules = React.useMemo(() => hits.map((h) => h.rule), [hits]);
  const facts = React.useMemo(() => hits.map((h) => factsOf(kind, hits, h, items)), [kind, hits, items]);
  const next = useNextLine(list, rules, onEmpty);
  if (!hits.length) {
    return <p className={cn(CARD, "py-3.5 text-muted-foreground")}>No rules yet. {kind.open ? `Every ${kind.word[0]} is ${kind.yes.toLowerCase()}.` : `Nothing is open.${onRemove ? ` Add a rule, or allow single ${kind.word[1]} below.` : ""}`}</p>;
  }
  return (
    <div ref={list} className={CARD}>
      <ul aria-label="Rules" className="divide-y">
        {hits.slice(0, all ? undefined : FOLD).map(({ rule }, i) => {
          const fact = facts[i] as RuleFacts;
          return (
            <li key={keyOf(rule)} data-rule className="flex items-start gap-2 py-2">
              <RuleTag effect={rule.effect} open={kind.open} />
              <div className="min-w-0 flex-1 wrap-anywhere">
                <code className="font-mono text-code">{rule.pattern}</code>
                <div className={cn(MINOR, "empty:hidden")}>{whatItMatches(kind, rule, fact)}</div>
                {fact.note && <div className={cn("text-xs", fact.flag === "every" ? "text-muted-foreground" : "text-warn")}>{fact.note}</div>}
              </div>
              {onRemove && (
                <IconButton label={`Remove ${effectLabel(rule.effect, kind.open)} ${rule.pattern}`} onClick={() => { next.current = i; onRemove(rule); }}>
                  <X aria-hidden />
                </IconButton>
              )}
            </li>
          );
        })}
      </ul>
      {hits.length > FOLD && (
        <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => onAll(!all)}>
          {all ? "Show fewer" : `Show all ${hits.length.toLocaleString("en-US")}`}
        </Button>
      )}
    </div>
  );
}
