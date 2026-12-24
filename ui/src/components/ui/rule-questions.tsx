import * as React from "react";

import { ConfirmDialog } from "@/components/ConfirmDialog";
import { changeOf, decide, hitsOf, inTheWay, sayItems, type RuleHits, type RuleItem, type RuleKind, type RuleSet } from "@/lib/rule";
import { plural } from "@/lib/values";

export type RuleQuestion = { ask: "start"; set: RuleSet } | { ask: "clash"; item: RuleItem } | { ask: "drop" };

interface Props {
  kind: RuleKind;
  hits: RuleHits[];
  items: RuleItem[];
  question: RuleQuestion | null;
  onClose: () => void;
  onAnswer: (question: RuleQuestion) => void;
}

function Named({ label, items }: { label: string; items: RuleItem[] }) {
  return items.length ? <p className="wrap-anywhere"><b>{label} {items.length.toLocaleString("en-US")}:</b> {sayItems(items, 6)}</p> : null;
}

function Start({ kind, hits, items, set }: Omit<Props, "question" | "onClose" | "onAnswer"> & { set: RuleSet }) {
  const now = hitsOf(kind, set.rules, items);
  const { opens, closes } = changeOf(kind, hits, now, items);
  return (
    <div className="grid gap-2">
      <p>{set.about}. {kind.says(items.filter((i) => decide(kind, now, i.id).ok).length, items.length)}</p>
      {hits.length > 0 && <p>It replaces the {plural(hits.length, "rule")} you have now.</p>}
      <Named label="Opens" items={opens} />
      <Named label="Closes" items={closes} />
      <p className="text-muted-foreground">Nothing applies until you save.</p>
    </div>
  );
}

const SAYS = {
  open: { one: "leaves it out. To read it, that rule has to go.", many: "leave it out. To read it, they have to go." },
  closed: { one: "denies it, and a rule that denies always wins. To allow it, that rule has to go.", many: "deny it, and a rule that denies always wins. To allow it, they have to go." },
};

function Others({ without, items, are }: { without: string; items: RuleItem[]; are: string }) {
  if (!items.length) return null;
  const count = items.length === 1 ? "one more is" : `${items.length.toLocaleString("en-US")} more are`;
  return <p>Without {without}, {count} {are} too: {sayItems(items, 6)}.</p>;
}

function Clash({ kind, hits, items, item }: Omit<Props, "question" | "onClose" | "onAnswer"> & { item: RuleItem }) {
  const gone = inTheWay(hits, item.id);
  const several = gone.length > 1;
  const { opens } = changeOf(kind, hits, hits.filter((h) => !gone.includes(h.rule)), items);
  const others = opens.filter((i) => i.id !== item.id);
  return (
    <div className="grid gap-2 wrap-anywhere">
      <p>
        {several ? `${gone.length} rules` : "The rule"}{" "}
        {gone.map((r, i) => <React.Fragment key={r.pattern}>{i > 0 && " and "}<code className="font-mono">{r.pattern}</code></React.Fragment>)}{" "}
        {SAYS[kind.open ? "open" : "closed"][several ? "many" : "one"]}
      </p>
      <Others without={several ? "them" : "the rule"} items={others} are={kind.open ? "read" : "open"} />
    </div>
  );
}

function wordsOf({ kind, hits, items }: Props, question: RuleQuestion) {
  if (question.ask === "start") return { title: `Start from “${question.set.name}”?`, description: <Start kind={kind} hits={hits} items={items} set={question.set} />, confirmLabel: "Use these rules" };
  if (question.ask === "drop") return { title: "Discard your changes?", description: "The rules go back to how they were last saved.", confirmLabel: "Discard changes", cancelLabel: "Keep editing" };
  const n = inTheWay(hits, question.item.id).length;
  return {
    title: `${kind.open ? "Read" : "Allow"} “${question.item.id}”?`,
    description: <Clash kind={kind} hits={hits} items={items} item={question.item} />,
    confirmLabel: n > 1 ? `Remove ${n} rules` : "Remove the rule",
  };
}

/** The one question that is open. Its words stay as they were while it closes. */
export function RuleQuestions(props: Props) {
  const { question, onClose, onAnswer } = props;
  const last = React.useRef<ReturnType<typeof wordsOf> | null>(null);
  if (question) last.current = wordsOf(props, question);
  if (!last.current) return null;
  return <ConfirmDialog {...last.current} open={question !== null} onOpenChange={(open) => { if (!open) onClose(); }} onConfirm={() => { if (question) onAnswer(question); }} />;
}
