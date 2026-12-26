import * as React from "react";
import { Plus } from "lucide-react";

import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { countOf, hitsOf, holds, isPlain, keyOf, wrongPattern, type Rule, type RuleEffect } from "@/lib/rule";
import { plural, sayCount } from "@/lib/values";
import { Few, withCount } from "@/pages/connections/parts";
import { KINDS, patternsOf, stateOf, type Item, type Items, type Rules, type State, type What } from "./toolRules";

interface PatternsProps {
  what: What;
  items: Items;
  rules: Rules;
  state: State;
  /** Left out where nothing can be changed. */
  onRules?: (rules: Rule[]) => void;
}

const named = (items: Item[], most: number) => `${items.slice(0, most).map((i) => i.title).join(", ")}${items.length > most ? ` and ${sayCount(items.length - most)} more` : ""}`;

/** The rules that cover more than one name, or a name that is not there, each with what it does today. */
export function Patterns({ what, items, rules, state, onRules }: PatternsProps) {
  const [adding, setAdding] = React.useState(false);
  const all = items[what];
  const wide = patternsOf(what, rules[what], state, all);
  const single = rules[what].length - wide.length;
  const [one] = KINDS[what].word;
  return (
    <SectionCard title={withCount("Patterns", wide.length)} action={onRules && <Button type="button" variant="outline" onClick={() => setAdding(true)}><Plus aria-hidden />Add a pattern</Button>}>
      <div className="grid gap-2">
        <p className="text-muted-foreground">A pattern such as <code className="font-mono">{KINDS[what].example}</code> covers every name that starts this way, also later ones. A rule that denies always wins.</p>
        {wide.length === 0 && <p>None.</p>}
        <Few items={wide} few={8} label="Patterns" idOf={({ rule }) => keyOf(rule)}>
          {({ rule, facts }) => (
            <li className="flex items-start gap-2 border-b py-1.5 last:border-b-0">
              <div className="min-w-0 flex-1 wrap-anywhere">
                <span className="font-semibold">{rule.effect === "allow" ? "Allow" : "Deny"}</span> <code className="font-mono">{rule.pattern}</code>
                <span className="block text-muted-foreground">{sayPattern(what, rule, facts, all.length)}</span>
              </div>
              {onRules && <Button type="button" variant="link" className="shrink-0 px-1" aria-label={`Remove ${rule.effect === "allow" ? "Allow" : "Deny"} ${rule.pattern}`} onClick={() => onRules(rules[what].filter((r) => r !== rule))}>Remove</Button>}
            </li>
          )}
        </Few>
        {single > 0 && <p className="text-muted-foreground">{plural(single, "more rule")} {single === 1 ? "names" : "name"} a single {one}. {single === 1 ? "It is" : "They are"} in the list.</p>}
      </div>
      {adding && <AddPattern what={what} items={items} rules={rules} state={state} onClose={() => setAdding(false)} onAdd={(rule) => { onRules!([...rules[what], rule]); setAdding(false); }} />}
    </SectionCard>
  );
}

function sayPattern(what: What, rule: Rule, { matched, flag, note }: ReturnType<typeof patternsOf>[number]["facts"], all: number): string {
  const [one] = KINDS[what].word;
  if (flag === "none") return isPlain(rule.pattern) ? `There is no ${one} with this name` : `Fits no ${one} today`;
  if (flag === "all-denied") return "Does nothing: another rule denies all of them";
  if (flag === "every" || matched.length === all) return `Every ${one}, also later ones`;
  if (flag) return note;
  return `${countOf(KINDS[what], matched.length)}: ${named(matched as Item[], 3)}`;
}

function AddPattern({ what, items, rules, state, onClose, onAdd }: Omit<PatternsProps, "onRules"> & { onClose: () => void; onAdd: (rule: Rule) => void }) {
  const [effect, setEffect] = React.useState<RuleEffect>("allow");
  const [typed, setTyped] = React.useState("");
  const kind = KINDS[what];
  const rule: Rule = { effect, pattern: typed.trim() };
  const wrong = (text: string) => {
    if (text === "") return "";
    return wrongPattern(kind, text) || (holds(rules[what], { effect, pattern: text }) ? "This rule is there already." : "");
  };
  return (
    <Sheet
      open
      kind="small"
      title={`Add a pattern for ${kind.word[1]}`}
      onClose={onClose}
      dirty={typed !== ""}
      onSubmit={() => onAdd(rule)}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">Add</Button></>}
    >
      <RadioField<RuleEffect> label="What it does" value={effect} onChange={setEffect} options={[{ value: "allow", label: "Allow" }, { value: "deny", label: "Deny", help: "It wins over every rule that allows." }]} />
      <TextField label="Pattern" required max={200} code example={kind.example} missing="Type a pattern." help="* stands for any letters. Without it, the pattern is one whole name." value={typed} onChange={setTyped} check={(v) => wrong(v.trim())} />
      {rule.pattern && !wrong(rule.pattern) && <Preview what={what} items={items} rules={rules} was={state} rule={rule} />}
      <p className="text-muted-foreground">It counts after you save the rules.</p>
    </Sheet>
  );
}

/** What the pattern fits today, and what it opens or closes. */
function Preview({ what, items, rules, was, rule }: { what: What; items: Items; rules: Rules; was: State; rule: Rule }) {
  const kind = KINDS[what];
  const all = items[what];
  const { ids } = hitsOf(kind, [rule], all)[0]!;
  const fits = all.filter((i) => ids.has(i.id));
  if (fits.length === 0) return <p role="status" className="text-muted-foreground">It fits no {kind.word[0]} today. It counts when one with such a name is added.</p>;
  const now = stateOf({ ...rules, [what]: [...rules[what], rule] }, items);
  const changed = fits.filter((i) => was.usable(what, i) !== now.usable(what, i));
  return (
    <div role="status" className="grid gap-1 border-l-3 border-l-primary pl-2 wrap-anywhere">
      <p>It fits {fits.length === all.length ? <b>every {kind.word[0]}</b> : <><b>{countOf(kind, fits.length)}</b>: {named(fits, 6)}</>}.</p>
      <p>{sayDoes(rule.effect, changed.length, fits, now.decided(what, fits[0]!.id).ok)}</p>
    </div>
  );
}

function sayDoes(effect: RuleEffect, changed: number, fits: Item[], allowed: boolean): string {
  const of = changed === fits.length ? (changed === 1 ? "it" : `all ${sayCount(changed)}`) : `${sayCount(changed)} of them`;
  if (changed > 0) return effect === "allow" ? `Its people can then use ${of}.` : `Its people can then no longer use ${of}.`;
  if (effect === "deny") return "Nothing changes today: none of them can be used now.";
  return allowed && fits.some((i) => i.through.length > 0) ? "Nothing changes today: they can be used already, or no connection for them is allowed." : "Nothing changes today: they can be used already, or another rule denies them.";
}
