import { useMemo, useState } from "react";

import { useChangeParts, type ChangePart, type KnowledgeChangeDetail } from "@/api/portal/hooks/knowledgeChanges";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { ChangedWords } from "@/components/ui/compare";
import { Note } from "@/components/ui/say";
import { compareWords } from "@/lib/compare";
import { Part } from "../parts/ThingPage";

type Look = "changed" | "before" | "after";

const LOOKS: { value: Look; label: string; text: string }[] = [
  { value: "changed", label: "What is different, marked in the text", text: "What changed" },
  { value: "before", label: "Only what was there before", text: "Before" },
  { value: "after", label: "Only what is there after it", text: "After" },
];

const WORD = "rounded-sm border bg-muted px-1.75 py-0.5 text-xs wrap-anywhere";

/** Tags or owners: what was taken away, what was added, and what stayed. */
function Words({ part, look }: { part: ChangePart; look: Look }) {
  const { added = [], removed = [], kept = [] } = part;
  const shown = [...(look === "after" ? [] : removed.map((w) => [w, "removed"])), ...(look === "before" ? [] : added.map((w) => [w, "added"])), ...kept.map((w) => [w, "kept"])] as [string, "removed" | "added" | "kept"][];
  if (shown.length === 0) return <p className="text-muted-foreground">Nothing</p>;
  return (
    <ul className="flex flex-wrap gap-1.5">
      {shown.map(([word, what]) => (
        <li key={`${what} ${word}`} className={WORD}>
          {look !== "changed" || what === "kept" ? word : <ChangedWords words={[{ mark: what, text: word }]} />}
        </li>
      ))}
    </ul>
  );
}

const TEXT = "whitespace-pre-line wrap-anywhere";

function Text({ part: { before, after, cut }, look }: { part: ChangePart; look: Look }) {
  const words = useMemo(() => compareWords(before, after), [before, after]);
  const end = cut && <span className="text-muted-foreground"> … The text goes on.</span>;
  if (look !== "changed") {
    const text = look === "before" ? before : after;
    return <div className={TEXT}>{text || <span className="text-muted-foreground">Nothing</span>}{text && end}</div>;
  }
  return (
    <div className="grid gap-1">
      {before === "" && <p className="text-muted-foreground">There was nothing before.</p>}
      {after === "" && <p className="text-muted-foreground">It is empty now. Before:</p>}
      <div className={TEXT}><ChangedWords words={words} />{end}</div>
    </div>
  );
}

/** What a change did, passage by passage: marked in the text, or only one side of it. */
export function ChangeParts({ change }: { change: KnowledgeChangeDetail }) {
  const [look, setLook] = useState<Look>("changed");
  const { shown, left, failed, loading, onMore } = useChangeParts(change);
  return (
    <Part title={<span className="flex flex-wrap items-center justify-between gap-2">What was changed<SegmentedControl label="What to show" value={look} onChange={setLook} options={LOOKS} /></span>}>
      {change.parts_total > change.parts.length && <p className="text-muted-foreground">{change.parts_total} passages of a long text are different. The rest is the same.</p>}
      <div className="grid gap-4">
        {shown.map((part, i) => (
          <section key={i} className="grid grid-cols-[minmax(0,1fr)] gap-1">
            <h3 className="font-medium wrap-anywhere">{part.label}{part.heading && <span className="font-normal text-muted-foreground">, under “{part.heading}”</span>}</h3>
            {part.words ? <Words part={part} look={look} /> : <Text part={part} look={look} />}
          </section>
        ))}
      </div>
      {failed && <Note tone="error"><b>The rest could not be loaded.</b> What you see here is complete.</Note>}
      {left > 0 && (
        <div className="flex items-center gap-3">
          <Button type="button" variant="outline" busy={loading && "Loading…"} onClick={onMore}>{failed ? "Try again" : `Show ${Math.min(10, left)} more`}</Button>
          <span role="status" className="text-muted-foreground">{shown.length} of {change.parts_total}</span>
        </div>
      )}
    </Part>
  );
}
