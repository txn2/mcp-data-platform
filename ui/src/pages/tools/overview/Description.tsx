import { useRef, useState } from "react";
import { Pencil } from "lucide-react";

import { useSaveText } from "@/api/admin/hooks/platformText";
import type { ToolPage } from "@/api/admin/hooks/tools";
import { changedSince } from "@/api/changes";
import { useName } from "@/api/portal/hooks/names";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { CompareText } from "@/components/ui/compare";
import { When } from "@/components/ui/values";
import { sayCount } from "@/lib/values";
import { titleOf } from "../words";
import { DescriptionEditor } from "./DescriptionEditor";

const FIRST = 900;
const LONG = 1100;

/** The first paragraphs of a long text. */
function startOf(text: string): string {
  const cut = text.lastIndexOf("\n\n", FIRST);
  return cut > 0 ? text.slice(0, cut) : `${text.slice(0, FIRST)}…`;
}

function Text({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  const long = text.length > LONG;
  return (
    <>
      <p className="max-w-190 leading-relaxed whitespace-pre-line wrap-anywhere">{long && !all ? startOf(text) : text}</p>
      {long && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setAll(!all)}>{all ? "Show less" : `Show all ${sayCount([...text].length)} characters`}</Button>}
    </>
  );
}

function BackToOriginal({ tool, onClose }: { tool: ToolPage; onClose: () => void }) {
  const save = useSaveText(tool.text_key);
  const by = useName(tool.changed?.by) || tool.changed?.by || "someone";
  const restore = async () => {
    try {
      await save.mutateAsync({ now: tool.description, version: tool.text_version, said: "The original description was restored" });
      onClose();
    } catch (e) {
      throw changedSince(e) ? new Error("Another person changed this text after you opened the page. Close this dialog and check the new text first.") : e;
    }
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => { if (!open) onClose(); }}
      title="Restore the original description?"
      description={`The text of ${by} is replaced by the original description of “${titleOf(tool)}”. The current text is kept in the change log.`}
      confirmLabel="Restore original"
      busyLabel="Saving…"
      cancelLabel="Cancel"
      onConfirm={restore}
    />
  );
}

/** Where a text comes from that nobody changed here. */
function Unchanged({ tool: { description, original_from, kind, connection } }: { tool: ToolPage }) {
  if (original_from === "file") return <p className="text-muted-foreground">This text is set in the configuration file of the server.</p>;
  return description ? <p className="text-muted-foreground">This is the original text{kind === "mcp" && `, provided by the server of ${connection}`}.</p> : null;
}

function Origin({ tool, comparing, onCompare, onBack }: { tool: ToolPage; comparing: boolean; onCompare: () => void; onBack: () => void }) {
  const by = useName(tool.changed?.by);
  if (!tool.changed) return <Unchanged tool={tool} />;
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
      <span className="text-muted-foreground">Last changed by {by || tool.changed.by || "unknown"}, <When at={tool.changed.at} /></span>
      {tool.original && <Button type="button" variant="link" className="px-1" onClick={onCompare}>{comparing ? "Hide changes" : "View changes"}</Button>}
      {!tool.read_only && <Button type="button" variant="link" className="px-1" onClick={onBack}>Restore original…</Button>}
    </div>
  );
}

const NONE = "No description. Assistants see only the name and the arguments of this tool and may use it incorrectly.";

/** What assistants read about the tool, where the text comes from, and changing it. */
export function Description({ tool, onRead }: { tool: ToolPage; onRead: () => Promise<ToolPage | undefined> }) {
  const [part, setPart] = useState<"" | "edit" | "compare" | "back">("");
  const edit = useRef<HTMLButtonElement>(null);
  const done = () => {
    setPart("");
    // The button comes back with the text.
    setTimeout(() => edit.current?.focus());
  };
  if (part === "edit") return <DescriptionEditor tool={tool} onRead={onRead} onDone={done} />;
  const comparing = part === "compare" && Boolean(tool.changed);
  return (
    <SectionCard title="Description for assistants" action={tool.read_only ? undefined : <Button ref={edit} type="button" variant="outline" onClick={() => setPart("edit")}><Pencil aria-hidden />{tool.description ? "Edit" : "Add description"}</Button>}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
        {comparing ? <CompareText label="Changes" before={tool.original} after={tool.description} /> : tool.description ? <Text text={tool.description} /> : <p>{NONE}</p>}
        <Origin tool={tool} comparing={comparing} onCompare={() => setPart(comparing ? "" : "compare")} onBack={() => setPart("back")} />
      </div>
      {part === "back" && <BackToOriginal tool={tool} onClose={() => setPart("")} />}
    </SectionCard>
  );
}
