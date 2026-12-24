import * as React from "react";
import { ChevronDown } from "lucide-react";

import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { decide, hitsOf, inTheWay, letIn, sameRules, undoing, withOwn, type OwnRule, type Rule, type RuleEffect, type RuleItem, type RuleKind, type RuleSet } from "@/lib/rule";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "./dropdown-menu";
import { Form } from "./form";
import { RuleAdd } from "./rule-add";
import { RuleItems } from "./rule-items";
import { FOLD, RuleLines } from "./rule-lines";
import { CLEAR_OF_BAR, RuleHeading } from "./rule-parts";
import { RuleQuestions, type RuleQuestion } from "./rule-questions";
import { RuleSave } from "./rule-save";
import { Loading, NotLoaded, Note } from "./say";

export interface RuleEditorProps {
  kind: RuleKind;
  /** Everything the rules are about today. */
  items: RuleItem[];
  /** The rules as they are saved. */
  saved: Rule[];
  /** Resolves once they are saved. An error says why they were not. */
  onSave: (rules: Rule[]) => Promise<void>;
  /** Ready-made lists to begin with. */
  sets?: RuleSet[];
  /** This reader may only look. */
  still?: boolean;
  /** Everything is closed, whatever the rules say: what the page says, and what each item says. */
  shut?: { note: string; why: string };
  load?: "loading" | "failed";
  onAgain?: () => void;
}

const whyFailed = (err: unknown) => (err instanceof Error && err.message ? err.message.replace(/[.\s]+$/, "") : "the connection dropped");

/** The rules on the page beside those that are saved. */
function useDraft({ saved, onSave }: RuleEditorProps) {
  const [base, setBase] = React.useState(saved);
  const [rules, setRules] = React.useState(saved);
  const [from, setFrom] = React.useState(saved);
  const [saving, setSaving] = React.useState(false);
  const [failed, setFailed] = React.useState("");
  const dirty = !sameRules(base, rules);
  // Somebody else saved, or our own save came back. What was changed here is kept.
  if (saved !== from) {
    setFrom(saved);
    if (!sameRules(saved, from)) {
      setBase(saved);
      if (!dirty) setRules(saved);
    }
  }
  const save = async () => {
    setSaving(true);
    setFailed("");
    try {
      await onSave(rules);
      setBase(rules);
      toast({ text: "Rules saved" });
    } catch (err) {
      setFailed(`The rules were not saved: ${whyFailed(err)}. Your changes are still here, and the saved rules still apply. Try again.`);
    } finally {
      setSaving(false);
    }
  };
  /** Changes the rules and says so, with a way back that keeps what is done after it. */
  const change = (next: Rule[], said?: string) => {
    if (said) {
      const undo = undoing(rules, next);
      toast({ text: said, undo: () => setRules(undo) });
    }
    setRules(next);
  };
  const discard = () => {
    change(base, "Changes discarded");
    setFailed("");
  };
  return { base, rules, dirty, saving, failed: dirty ? failed : "", save, change, discard };
}

function StartFrom({ sets, onPick }: { sets: RuleSet[]; onPick: (set: RuleSet) => void }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="outline" aria-label="Start from a ready-made set">Start from<ChevronDown aria-hidden /></Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-68">
        {sets.map((set) => (
          <DropdownMenuItem key={set.name} className="max-md:min-h-11" onSelect={() => onPick(set)}>
            <span className="min-w-0 flex-1 wrap-anywhere">
              <span className="block font-medium">{set.name}</span>
              <span className="block text-xs text-muted-foreground">{set.about}</span>
            </span>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function sayGone(gone: Rule[]): string {
  const names = gone.map((r) => r.pattern).join(", ");
  return gone.length > 1 ? `Removed ${gone.length} rules: ${names}` : `Removed the rule ${names}`;
}

/**
 * Who or what is let through, by rules that also cover what is added later. The
 * result stands first in a sentence, each rule says what it matches, and every
 * item says which rule decided.
 */
export function RuleEditor(props: RuleEditorProps) {
  if (props.load === "failed") return <NotLoaded what="The rules" still="Nothing was changed. The saved rules still apply." onRetry={props.onAgain} />;
  if (props.load) return <Loading />;
  return <Editing {...props} />;
}

/** Everything a person can do to the rules, and the question that comes first when one is in the way. */
function useEditing(props: RuleEditorProps) {
  const { kind, items } = props;
  const draft = useDraft(props);
  const { base, rules, dirty } = draft;
  const [typed, setTyped] = React.useState("");
  const [all, setAll] = React.useState(false);
  const [question, setQuestion] = React.useState<RuleQuestion | null>(null);
  const was = React.useMemo(() => hitsOf(kind, base, items), [kind, base, items]);
  const hits = React.useMemo(() => hitsOf(kind, rules, items), [kind, rules, items]);
  const holds = typed.trim() !== "";
  useUnsavedChangesGuard(dirty || holds);
  const add = (effect: RuleEffect, pattern: string) => {
    if (rules.length >= FOLD) setAll(true);
    draft.change([...rules, { effect, pattern }]);
    setTyped("");
  };
  const remove = (rule: Rule) => draft.change(rules.filter((r) => r !== rule), sayGone([rule]));
  const own = (item: RuleItem, effect: OwnRule) => {
    const next = withOwn(kind, rules, hits, item.id, effect);
    if (next) draft.change(next);
    else setQuestion({ ask: "clash", item });
  };
  const answer = (q: RuleQuestion) => {
    setQuestion(null);
    if (q.ask === "clash") draft.change(letIn(kind, hits, q.item.id), sayGone(inTheWay(hits, q.item.id)));
    if (q.ask === "start") draft.change(q.set.rules, `Rules replaced with “${q.set.name}”`);
    if (q.ask === "drop") {
      draft.discard();
      setTyped("");
    }
  };
  const save = () => {
    if (!draft.saving && dirty) void draft.save();
  };
  return { ...draft, typed, setTyped, holds, all, setAll, question, setQuestion, was, hits, add, remove, own, answer, save };
}

type Edit = ReturnType<typeof useEditing>;

function RulesSection({ kind, items, sets = [], edit, fixed }: RuleEditorProps & { edit: Edit; fixed: boolean }) {
  const box = React.useId();
  const toBox = React.useCallback(() => document.getElementById(box)?.focus(), [box]);
  const { rules, hits } = edit;
  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <div className="flex min-h-control flex-wrap items-center justify-between gap-2">
        <RuleHeading count={rules.length}>Rules</RuleHeading>
        {sets.length > 0 && !fixed && <StartFrom sets={sets} onPick={(set) => edit.setQuestion({ ask: "start", set })} />}
      </div>
      <RuleLines kind={kind} hits={hits} items={items} all={edit.all} onAll={edit.setAll} onEmpty={toBox} onRemove={fixed ? undefined : edit.remove} />
      {!fixed && <RuleAdd id={box} kind={kind} hits={hits} items={items} text={edit.typed} onText={edit.setTyped} onAdd={edit.add} />}
    </section>
  );
}

function Editing(props: RuleEditorProps) {
  const { kind, items, still, shut } = props;
  const edit = useEditing(props);
  const { rules, hits } = edit;
  const fixed = Boolean(still || shut);
  const open = shut ? 0 : items.filter((i) => decide(kind, hits, i.id).ok).length;
  return (
    <Form onSubmit={edit.save} className={cn("gap-5", CLEAR_OF_BAR)}>
      {shut && <Note tone="warn">{shut.note}</Note>}
      <div>
        <p role="status" className="text-base">{kind.says(open, items.length)}</p>
        <p className="text-muted-foreground">{kind.how}</p>
      </div>
      <RulesSection {...props} edit={edit} fixed={fixed} />
      <RuleItems kind={kind} hits={hits} rules={rules} items={items} shut={shut?.why} onOwn={fixed ? undefined : edit.own} />
      {still && <p className="text-muted-foreground">Only an administrator can change this.</p>}
      {!fixed && <RuleSave kind={kind} items={items} was={edit.was} now={hits} dirty={edit.dirty} typed={edit.holds} saving={edit.saving} failed={edit.failed} onDiscard={() => edit.setQuestion({ ask: "drop" })} />}
      <RuleQuestions kind={kind} hits={hits} items={items} question={edit.question} onClose={() => edit.setQuestion(null)} onAnswer={edit.answer} />
    </Form>
  );
}
