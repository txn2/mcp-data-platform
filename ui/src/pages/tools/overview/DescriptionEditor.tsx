import { useEffect, useRef, useState } from "react";

import { useSaveText } from "@/api/admin/hooks/platformText";
import type { ToolPage } from "@/api/admin/hooks/tools";
import { changedSince } from "@/api/changes";
import { useName } from "@/api/portal/hooks/names";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { TextBox } from "@/components/ui/document-parts";
import { Form } from "@/components/ui/form";
import { Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import { useIsMobile } from "@/hooks/useIsMobile";
import { whyNot } from "@/lib/discussion";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { plural } from "@/lib/values";

const LONG = 2000;
const length = (text: string) => [...text].length;

function Length({ text }: { text: string }) {
  const n = length(text);
  return <>{plural(n, "character")}.{n > LONG && <> <b>This description is long.</b> Assistants load it in every conversation, together with the descriptions of all other tools.</>}</>;
}

/** The text the tool came with, beside the one that is written. */
function Original({ text, onUse }: { text: string; onUse: () => void }) {
  const phone = useIsMobile();
  const [open, setOpen] = useState(false);
  const shown = !phone || open;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-1.5">
      {phone ? <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide original" : "Show original"}</Button> : <h3 className="font-medium">Original</h3>}
      {shown && <TextBox label="Original description">{text}</TextBox>}
      {shown && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={onUse}>Copy original to the field</Button>}
    </div>
  );
}

function SavedFirst({ by, theirs }: { by?: string; theirs: string }) {
  const [open, setOpen] = useState(false);
  const name = useName(by);
  return (
    <div role="alert" className="grid gap-2">
      <Note tone="warn" title={`${name || by || "Someone"} changed this text while you were editing.`}>If you save, your text replaces the other text. <Button type="button" variant="link" size="text" onClick={() => setOpen(!open)}>{open ? "Hide other text" : "Show other text"}</Button></Note>
      {open && <TextBox label="Other text">{theirs}</TextBox>}
    </div>
  );
}

const needed = ({ changed, original }: ToolPage) => `Write a description, or press “Cancel”${changed && original ? " and then “Restore original”" : ""}.`;

type Based = Pick<ToolPage, "description" | "text_version" | "changed">;

/** Writes the text assistants read about a tool. What is typed stays until it is saved or given up. */
export function DescriptionEditor({ tool, onRead, onDone }: { tool: ToolPage; onRead: () => Promise<ToolPage | undefined>; onDone: () => void }) {
  const [based, setBased] = useState<Based>(tool);
  const [text, setText] = useState(tool.description);
  const [clash, setClash] = useState<{ by?: string } | null>(null);
  const [failed, setFailed] = useState("");
  const [asking, setAsking] = useState(false);
  const save = useSaveText(tool.text_key);
  const dirty = text !== based.description;
  useUnsavedChangesGuard(dirty);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => box.current?.querySelector("textarea")?.focus(), []);

  const submit = async () => {
    setFailed("");
    try {
      await save.mutateAsync({ value: text, now: based.changed && based.description, version: based.text_version, said: "The description was saved. Assistants receive it when they next load the list of tools." });
      onDone();
    } catch (e) {
      const first = changedSince(e);
      if (!first) return setFailed(whyNot(e));
      const now = await onRead().catch(() => undefined);
      if (now) setBased(now);
      setClash(first);
    }
  };
  const label = failed ? "Try again" : clash ? "Save my text" : "Save";
  return (
    <SectionCard title="Description for assistants">
      <div ref={box}>
        <Form className="gap-3" onSubmit={() => void submit()}>
          <div className={tool.original ? "grid grid-cols-[minmax(0,1fr)] gap-4 md:grid-cols-2" : ""}>
            <TextAreaField label="Description" required rows={14} value={text} onChange={setText} missing={needed(tool)} help={<Length text={text} />} />
            {tool.original && <Original text={tool.original} onUse={() => setText(tool.original)} />}
          </div>
          {clash && <SavedFirst by={clash.by} theirs={based.description} />}
          {failed && <Note tone="error" title="The description could not be saved.">{failed} Your text is still in the field.</Note>}
          <div className="flex flex-wrap gap-2">
            <Button type="submit" busy={save.isPending && "Saving…"} disabled={!dirty && !clash}>{label}</Button>
            <Button type="button" variant="outline" disabled={save.isPending} onClick={() => (dirty ? setAsking(true) : onDone())}>Cancel</Button>
          </div>
        </Form>
      </div>
      <ConfirmDialog open={asking} onOpenChange={setAsking} title="Discard your changes?" description="The description is not changed." confirmLabel="Discard" cancelLabel="Keep editing" destructive onConfirm={onDone} />
    </SectionCard>
  );
}
