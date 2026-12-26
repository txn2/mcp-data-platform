import * as React from "react";

import { readPersonaPage, useSavePersona, type PersonaPage, type PersonaText, type TextMode } from "@/api/admin/hooks/personaPages";
import { SectionCard } from "@/components/patterns/SectionCard";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button } from "@/components/ui/button";
import { Form } from "@/components/ui/form";
import { Loading, Note } from "@/components/ui/say";
import { countWords } from "@/lib/documentMarkdown";
import { askToLeave, useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { plural } from "@/lib/values";

const MarkdownEditor = React.lazy(() => import("@/components/MarkdownEditor").then((m) => ({ default: m.MarkdownEditor })));

const MAX_BYTES = 32 * 1024;
const LONG_READ = 2000;

type Which = "description" | "instructions";
const TEXTS: Record<Which, { title: string; about: string; side: "before" | "after" }> = {
  description: { title: "Description", about: "An introduction to the platform for assistants.", side: "before" },
  instructions: { title: "Agent Instructions", about: "Rules for assistants.", side: "after" },
};

const bytes = (text: string) => new TextEncoder().encode(text).length;
const overBy = (text: string) => Math.ceil(Math.max(0, bytes(text) - MAX_BYTES) / 1024);

/** What an assistant reads in the end, put together as the server does. */
function readOf(which: Which, mode: TextMode, text: string, platform: string): string {
  const own = text.trim();
  if (!own) return platform;
  if (mode === "replace") return own;
  const both = TEXTS[which].side === "before" ? [own, platform] : [platform, own];
  return both.filter(Boolean).join("\n\n");
}

/** What the assistants of these people are told, besides or in place of the platform's own texts. */
export function InstructionsTab({ p }: { p: PersonaPage }) {
  const [open, setOpen] = React.useState<Which | null>(null);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
      <div className="grid max-w-[72ch] gap-1">
        <p>Assistants of people with this persona read this at the start of each conversation, after the built-in rules of the portal.</p>
        <p className="text-muted-foreground">If a person has several personas, assistants read the texts of all of them in order of priority. If one of them replaces the platform’s text, only that one is read.</p>
      </div>
      {(["description", "instructions"] as const).map((which) => (open === which
        ? <Write key={which} p={p} which={which} onDone={() => setOpen(null)} />
        : <Read key={which} text={p.texts[which]} which={which} onChange={p.editable && open === null ? () => setOpen(which) : undefined} />))}
    </div>
  );
}

const box = "max-h-85 overflow-y-auto rounded-md border bg-background px-3 py-2 outline-none wrap-anywhere focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring";
const Shown = ({ label, text }: { label: string; text: string }) => <div className={box} tabIndex={0} role="region" aria-label={label}><MarkdownRenderer content={text} bare /></div>;

function Read({ text, which, onChange }: { text: PersonaText; which: Which; onChange?: () => void }) {
  const { title, about, side } = TEXTS[which];
  const own = text.text.trim();
  return (
    <SectionCard title={title} action={onChange && <Button type="button" variant="link" className="px-1 max-md:min-w-11" aria-label={`${own ? "Edit" : "Add"}: ${title}`} onClick={onChange}>{own ? "Edit" : "Add"}</Button>}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
        <p className="text-muted-foreground">{about}</p>
        {!own && <p>No custom text. Assistants read the platform’s text.</p>}
        {own && (text.mode === "replace"
          ? <p><b>Replaces the platform’s text.</b> Assistants of people with this persona do not read the platform’s text.</p>
          : <p>Read {side} the platform’s text.</p>)}
        {own && <Shown label={title} text={text.text} />}
        <WhatIsRead read={text.read} which={which} together={own !== "" && text.mode === "add"} />
      </div>
    </SectionCard>
  );
}

/** The whole text as an assistant gets it, on demand, with how long it is. */
function WhatIsRead({ read, which, together }: { read: string; which: Which; together: boolean }) {
  const [open, setOpen] = React.useState(false);
  const words = countWords(read);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-1.5">
      <p className="text-muted-foreground">
        {together && "Together "}{plural(words, "word")}{which === "instructions" && words > LONG_READ && ". This text is long, and assistants read all of it in every conversation"}
      </p>
      <Button type="button" variant="link" className="px-0" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide preview" : "Show preview"}</Button>
      {open && <div className="w-full">{read.trim() ? <Shown label={`Preview: ${TEXTS[which].title}`} text={read} /> : <p>No text.</p>}</div>}
    </div>
  );
}

const MODES = (which: Which): { value: TextMode; label: string; text: string }[] => [
  { value: "add", label: `Add ${TEXTS[which].side} the platform’s text`, text: `Add ${TEXTS[which].side} the platform’s text` },
  { value: "replace", label: "Replace it", text: "Replace it" },
];

function useWriting(p: PersonaPage, which: Which, onDone: () => void) {
  const { title } = TEXTS[which];
  const start = p.texts[which];
  const [mode, setMode] = React.useState(start.mode);
  const [text, setText] = React.useState(start.text);
  const save = useSavePersona(p.name);
  const first = useSavedFirst({
    start: p,
    read: () => readPersonaPage(p.name),
    differ: (was, theirs) => (was.texts[which].text === theirs.texts[which].text && was.texts[which].mode === theirs.texts[which].mode ? [] : [{ label: title, theirs: theirs.texts[which].text || "No custom text" }]),
    onTheirs: (theirs) => { setMode(theirs.texts[which].mode); setText(theirs.texts[which].text); },
  });
  const dirty = text.trim() !== start.text.trim() || (mode !== start.mode && text.trim() !== "");
  const release = useUnsavedChangesGuard(dirty);
  const over = overBy(text);
  const why = whyNot({ dirty, over, clash: Boolean(first.note) });
  const send = () => {
    if (why || save.isPending) return;
    save.mutate(
      { parts: { [which]: { mode, text: text.trim() } }, version: first.based.version, said: () => "Saved. Assistants use the new text in their next conversation." },
      { onSuccess: () => { release(); onDone(); }, onError: (e) => void first.caught(e).then((clash) => clash && save.reset()) },
    );
  };
  return { start, mode, setMode, text, setText, over, why, send, saving: save.isPending, failed: save.error?.message, clash: first.note };
}

function Write({ p, which, onDone }: { p: PersonaPage; which: Which; onDone: () => void }) {
  const { title, about } = TEXTS[which];
  const { start, mode, setMode, text, setText, over, why, send, saving, failed, clash } = useWriting(p, which, onDone);
  const own = text.trim() !== "";
  return (
    <SectionCard title={title}>
      <Form onSubmit={send} className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
        <p className="text-muted-foreground">{about}</p>
        {clash ?? (failed && <Note tone="error" title="The text could not be saved.">{failed} Your text is not lost. Try again.</Note>)}
        <SegmentedControl label="How the text is used" value={mode} onChange={setMode} options={MODES(which)} className="max-w-full justify-self-start max-md:grid max-md:w-full" />
        <React.Suspense fallback={<Loading />}>
          <MarkdownEditor label={title} value={text} onChange={setText} saved={start.text} busy={saving} onSave={send} />
        </React.Suspense>
        {mode === "replace" && own && <Note tone="warn" title={`Assistants of people with this persona no longer read the ${title} of the platform.`}>Later changes to the platform’s text do not apply to them either.</Note>}
        {over > 0 && <Note tone="error" title={`The text is ${over} KB too long.`}>Move long rules to a Knowledge page and link to it here.</Note>}
        <WhatIsRead read={readOf(which, mode, text, start.platform)} which={which} together={mode === "add" && own} />
        <div className="flex flex-wrap items-center gap-2 max-md:*:grow">
          <Button type="submit" reason={why} busy={saving && "Saving…"}>{failed ? "Try again" : "Save"}</Button>
          <Button type="button" variant="outline" disabled={saving} onClick={() => askToLeave(onDone)}>Cancel</Button>
        </div>
      </Form>
    </SectionCard>
  );
}

function whyNot({ dirty, over, clash }: { dirty: boolean; over: number; clash: boolean }): string | undefined {
  if (clash) return "Choose which values to keep first.";
  if (over > 0) return "The text is too long.";
  return dirty ? undefined : "There are no changes to save.";
}
