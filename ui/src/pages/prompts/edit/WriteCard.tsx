import { lazy, Suspense, useState, type RefObject } from "react";
import { Braces, Copy } from "lucide-react";

import type { EditorHold } from "@/components/MarkdownEditor";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { useField } from "@/components/ui/field";
import { Loading, Note } from "@/components/ui/say";
import { copyText } from "@/lib/copyLink";
import { showNumber } from "@/lib/quantity";
import { namesOf } from "./draft";
import type { PromptWriting } from "./usePromptWriting";
import { askFor, keyOf, notYetValues, placeOf, swapValue, wordsInBraces } from "./values";
import { InsertSheet } from "./ValueSheets";

const MarkdownEditor = lazy(() => import("@/components/MarkdownEditor").then((m) => ({ default: m.MarkdownEditor })));

const LABEL = "What the assistant is told";
const LONGEST = 100_000;

/** The text has to be there and not too long, as every field of the form. */
function useText({ value, based, refused }: PromptWriting) {
  const over = value.text === based.value.text ? 0 : [...value.text].length - LONGEST;
  return useField({
    label: LABEL, required: true, blank: value.text.trim() === "", missing: "Write what the assistant should do.", error: refused("content"),
    check: () => (over > 0 ? `The text is ${showNumber(over)} characters too long. Take some out, then save it.` : ""),
  });
}

/** Where the text is written, with a button for what is different each time. */
export function WriteCard({ writing, editor, onSave }: { writing: PromptWriting; editor: RefObject<EditorHold | null>; onSave: () => void }) {
  const { value, change, busy } = writing;
  const field = useText(writing);
  const [inserting, setInserting] = useState(false);
  const names = namesOf(value);
  return (
    <SectionCard title={LABEL} action={<Button type="button" variant="outline" onClick={() => setInserting(true)}><Braces aria-hidden />Insert a value…</Button>}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
        <p className="text-muted-foreground">Write it as you would tell a colleague. For something that is different each time, such as a district, insert a value.</p>
        <div id={field.id} tabIndex={-1} className="outline-none" onFocus={(e) => { if (e.target === e.currentTarget) editor.current?.insert(""); }}>
          <Suspense fallback={<Loading label="Loading the editor" />}>
            <MarkdownEditor label={LABEL} value={value.text} onChange={(text) => change({ text })} max={LONGEST} busy={busy} onSave={onSave} minHeight="260px" values={names} hold={editor} />
          </Suspense>
        </div>
        {field.message && <p role="alert" className="text-destructive">{field.message}</p>}
        <Odd text={value.text} names={names} onText={(text) => change({ text })} />
        <Button type="button" variant="link" className="justify-self-start px-0" reason={value.text.trim() ? undefined : "Write the text first."} onClick={() => copyText(value.text, "The text", "The text is copied. Paste it into the chat with your assistant, and put your values in for {{ }}.")}><Copy aria-hidden />Copy the text to try it in a chat</Button>
      </div>
      {inserting && <InsertSheet known={names} onClose={() => setInserting(false)} onInsert={(name, help) => {
        if (help) change({ helps: { ...value.helps, [name]: help } });
        editor.current?.insert(placeOf(name));
      }} />}
    </SectionCard>
  );
}

const Word = ({ children }: { children: string }) => <code className="font-mono text-code">{children}</code>;
const FEW = 3;

/** What looks like a value and is none, with a way to make it one. */
function Odd({ text, names, onText }: { text: string; names: string[]; onText: (text: string) => void }) {
  const [wrong] = notYetValues(text, names);
  const words = wordsInBraces(text, names);
  const first = words[0];
  return (
    <div role="status" className="grid gap-2 empty:hidden">
      {wrong && (
        <Note tone="warn">
          <Word>{placeOf(wrong)}</Word> is not a value yet. A name can have letters, numbers and _ only.{" "}
          <Button type="button" variant="link" className="px-0" onClick={() => onText(swapValue(text, wrong, keyOf(wrong)))}>Make it <Word>{placeOf(keyOf(wrong))}</Word></Button>
        </Note>
      )}
      {first && (
        <Note>
          {words.length === 1 ? <><Word>{`{${first}}`}</Word> stays in the text as it is.</> : <>{words.length} words in {"{ }"} stay in the text as they are: {words.slice(0, FEW).map((w, i) => <span key={w}>{i > 0 && ", "}<Word>{`{${w}}`}</Word></span>)}{words.length > FEW && " …"}</>}{" "}
          Assistants ask only for values in {"{{ }}"}.{" "}
          <Button type="button" variant="link" className="px-0" onClick={() => onText(askFor(text, first))}>{words.length === 1 ? "Ask for it" : <>Ask for <Word>{`{${first}}`}</Word></>}</Button>
        </Note>
      )}
    </div>
  );
}
