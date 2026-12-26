import * as React from "react";

import { countOf, sayItems, tryRule, wrongPattern, type RuleEffect, type RuleHits, type RuleItem, type RuleKind } from "@/lib/rule";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { boxClass } from "./field";
import { FormContext } from "./form";
import { effectLabel, MINOR, RuleChoice } from "./rule-parts";

const EFFECTS: { value: RuleEffect; label: string }[] = [{ value: "allow", label: "Allow" }, { value: "deny", label: "Deny" }];

type Tried = ReturnType<typeof tryRule>;

function whyNothing(kind: RuleKind, effect: RuleEffect, { flag }: Tried): string {
  if (effect === "deny") return `every match is already ${kind.open ? "excluded" : "denied"}`;
  return flag === "all-denied" ? "every match is denied by another rule" : "every match is already allowed or denied";
}

function Effects({ kind, effect, tried, all }: { kind: RuleKind; effect: RuleEffect; tried: Tried; all: number }) {
  const { matched, opens, closes } = tried;
  if (!opens.length && !closes.length) return <div className="text-muted-foreground">No effect at the moment: {whyNothing(kind, effect, tried)}.</div>;
  const whole = opens.length === 1 ? "it" : "all of them";
  return (
    <>
      {opens.length > 0 && <div className="text-ok">{kind.open ? "Includes" : "Allows"} {opens.length === matched.length ? whole : `${opens.length.toLocaleString("en-US")}: ${sayItems(opens, 4)}`}.</div>}
      {closes.length > 0 && <div className="text-warn">{kind.open ? "Excludes" : "Denies"} {closes.length === all ? "everything" : `${closes.length.toLocaleString("en-US")}: ${sayItems(closes, 4)}`}.</div>}
    </>
  );
}

/** What the rule in the box matches, and what it would change. */
function Preview({ kind, effect, tried, all }: { kind: RuleKind; effect: RuleEffect; tried: Tried; all: number }) {
  const { matched, had } = tried;
  const none = `No matching ${kind.word[0]} at the moment. The rule applies when a matching one is added.`;
  return (
    <div className="border-l-3 border-l-primary pl-2 wrap-anywhere">
      {had && "This rule already exists."}
      {!had && !matched.length && none}
      {!had && matched.length > 0 && (
        <>
          <div>Matches <b>{matched.length === all ? `every ${kind.word[0]}` : countOf(kind, matched.length)}</b>: {sayItems(matched, 6)}.</div>
          <Effects kind={kind} effect={effect} tried={tried} all={all} />
        </>
      )}
    </div>
  );
}

/** A rule that is typed and not added holds up a save, and is not lost by it. */
function useHoldsSave(id: string, typed: string) {
  const form = React.useContext(FormContext);
  const [held, setHeld] = React.useState(false);
  const latest = React.useRef(typed);
  React.useEffect(() => {
    latest.current = typed;
    setHeld(false);
  }, [typed]);
  React.useEffect(
    () => form?.register(id, { label: "Add rule", problem: () => (latest.current ? "not added" : ""), reveal: () => setHeld(true) }),
    [form, id],
  );
  return held;
}

interface Props {
  id: string;
  kind: RuleKind;
  hits: RuleHits[];
  items: RuleItem[];
  text: string;
  onText: (text: string) => void;
  onAdd: (effect: RuleEffect, pattern: string) => void;
}

/** The rule in the box: what is wrong with it, or what it would do. */
function useTyped({ id, kind, hits, items, text, onAdd }: Props) {
  const [effect, setEffect] = React.useState<RuleEffect>(kind.open ? "deny" : "allow");
  const pattern = text.trim();
  const wrong = wrongPattern(kind, pattern);
  const held = useHoldsSave(id, pattern) && !wrong;
  const tried = React.useMemo(() => (pattern && !wrong ? tryRule(kind, hits, { effect, pattern }, items) : null), [kind, hits, items, effect, pattern, wrong]);
  const ready = Boolean(tried && !tried.had);
  const add = () => {
    if (!ready) return;
    onAdd(effect, pattern);
    document.getElementById(id)?.focus();
  };
  return { effect, setEffect, pattern, wrong, held, tried, ready, add };
}

/** A box for a pattern that says what it does while it is typed. */
export function RuleAdd(props: Props) {
  const { id, kind, items, text, onText } = props;
  const { effect, setEffect, pattern, wrong, held, tried, ready, add } = useTyped(props);
  const keys = (e: React.KeyboardEvent) => {
    if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
    // Enter adds the rule. It does not save the page.
    e.preventDefault();
    add();
  };
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      <label htmlFor={id} className="w-fit font-semibold">Add rule</label>
      <div className="flex min-w-0 items-stretch gap-2">
        {!kind.open && <RuleChoice label="Effect" value={effect} options={EFFECTS} onChange={setEffect} />}
        <input
          id={id}
          className={cn(boxClass, "min-w-0 flex-1 font-mono")}
          value={text}
          placeholder={kind.example}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          aria-describedby={`${id}-says`}
          aria-invalid={Boolean(wrong) || held || undefined}
          onChange={(e) => onText(e.target.value)}
          onKeyDown={keys}
        />
        <Button type="button" variant="outline" className="h-auto" disabled={!ready} onClick={add}>{kind.open ? effectLabel("deny", true) : "Add"}</Button>
      </div>
      {held && <p role="alert" className="text-destructive">This rule has not been added yet. Add it or clear the field.</p>}
      <div id={`${id}-says`} role="status">
        {wrong && <p className="text-destructive wrap-anywhere">{wrong}</p>}
        {tried && <Preview kind={kind} effect={effect} tried={tried} all={items.length} />}
        {!pattern && <p className={cn(MINOR, "wrap-anywhere [&_code]:font-mono")}>{kind.help}</p>}
      </div>
    </div>
  );
}
