import { lazy, Suspense, useState } from "react";

import type { PlatformText, TextName } from "@/api/admin/hooks/texts";
import { useName } from "@/api/portal/hooks/names";
import { SectionCard } from "@/components/patterns/SectionCard";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button } from "@/components/ui/button";
import { CompareText } from "@/components/ui/compare";
import { Loading, Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { FromBefore } from "@/pages/knowledge/parts/Writing";
import { Hints } from "./Hints";
import type { WritingState } from "./useWriting";
import { WORDS } from "./words";

const MarkdownEditor = lazy(() => import("@/components/MarkdownEditor").then((m) => ({ default: m.MarkdownEditor })));

function Origin({ text }: { text: PlatformText }) {
  const name = useName(text.changed_by);
  if (text.origin === "none") return <>Nothing is written yet.</>;
  if (text.origin === "file") return <>This is the original text, from the server’s configuration file</>;
  if (!text.changed_at) return <>Changed here</>;
  return <>Changed{text.changed_by && <> by <bdi>{name || text.changed_by}</bdi></>}, <When at={text.changed_at} /></>;
}

/** Where settings come from the server's file, the text is only read. */
function ReadOnly({ name, text }: { name: TextName; text: PlatformText }) {
  return (
    <SectionCard title={WORDS[name].label}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <Note>This text is set in the server’s configuration file. It cannot be changed here.</Note>
        {text.value.trim() ? <MarkdownRenderer content={text.value} bare /> : <p className="text-muted-foreground">Nothing is written.</p>}
      </div>
    </SectionCard>
  );
}

/** What putting the original back is called: without an original, the text is deleted. */
export const backWords = (text: PlatformText) => (text.original ? "Use the original…" : "Delete the text…");

/** The text and where it comes from, with the field to write it. */
export function TextCard({ name, state, onBack }: { name: TextName; state: WritingState; onBack: () => void }) {
  const { text, value, saving, change, save } = state;
  const [comparing, setComparing] = useState(false);
  if (!text.editable) return <ReadOnly name={name} text={text} />;
  const words = WORDS[name];
  const own = text.origin === "portal";
  return (
    <SectionCard title={words.label}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <span className="text-muted-foreground"><Origin text={text} /></span>
          {own && text.original && <Button type="button" variant="link" className="px-1" aria-expanded={comparing} onClick={() => setComparing(!comparing)}>{comparing ? "Hide the comparison" : "Compare with the original"}</Button>}
          {own && <Button type="button" variant="link" className="px-1" onClick={onBack}>{backWords(text)}</Button>}
        </div>
        <FromBefore {...state} />
        {comparing && own && <CompareText label="From the original to the text on the page" before={text.original} after={value} />}
        <Suspense fallback={<Loading label="Loading the editor" />}>
          <MarkdownEditor label={words.label} placeholder={words.placeholder} value={value} onChange={change} busy={saving} onSave={save} minHeight="360px" />
        </Suspense>
        <Hints name={name} state={state} />
      </div>
    </SectionCard>
  );
}
