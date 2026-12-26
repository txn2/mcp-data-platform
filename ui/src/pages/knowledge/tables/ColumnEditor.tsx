import { useEffect, useRef, useState, type KeyboardEvent } from "react";

import { changedSince } from "@/api/changes";
import type { Column } from "@/api/portal/catalog";
import { readTable, versionOf, type CatalogTable } from "@/api/portal/hooks/catalogTables";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { dropDraft, keepDraft, readDraft } from "@/lib/drafts";
import { columnRef } from "@/lib/entityRefs";
import { askToLeave, useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { showNumber } from "@/lib/quantity";
import { messageOf } from "../parts/sending";
import type { CatalogWriting } from "../parts/useCatalogWriting";
import { ROW_MAX } from "./words";

/** What a column's text is kept under in this browser until it is saved. */
export const columnDraft = (table: string, column: string) => `column:${columnRef(table, column)}`;

interface Theirs {
  by?: string;
  text: string;
  version: string;
}

interface Props {
  table: CatalogTable;
  column: Column;
  writing: CatalogWriting;
  /** There is another one without a description after it. */
  hasNext: boolean;
  onDone: (next: boolean) => void;
  /** Goes on in the whole editor. */
  onFull: () => void;
}

const COUNTED_FROM = 0.9;
const FORBIDDEN = 403;

function useColumnText({ table, column, writing, onDone }: Props) {
  const saved = column.aspects.description ?? "";
  const key = columnDraft(table.reference, column.name);
  const reference = columnRef(table.reference, column.name);
  const [text, setText] = useState(() => readDraft<string>(key)?.value ?? saved);
  const [version, setVersion] = useState(() => versionOf(table.column_versions?.[column.name], "description"));
  const [theirs, setTheirs] = useState<Theirs | null>(null);
  const [failure, setFailure] = useState("");
  const [refused, setRefused] = useState(false);
  const [busy, setBusy] = useState(false);
  const dirty = text.trim() !== saved;
  useUnsavedChangesGuard(dirty);
  useEffect(() => {
    if (dirty) keepDraft(key, text);
    else dropDraft(key);
  }, [dirty, key, text]);

  const clash = async (error: unknown) => {
    const since = changedSince(error);
    if (!since) {
      setRefused((error as { status?: number }).status === FORBIDDEN);
      return setFailure(messageOf(error));
    }
    const now = await readTable(table.reference);
    setTheirs({ by: since.by, text: now.columns.find((c) => c.name === column.name)?.aspects.description ?? "", version: versionOf(now.column_versions?.[column.name], "description") });
  };
  const close = (next: boolean) => {
    dropDraft(key);
    onDone(next);
  };
  const save = async (next: boolean) => {
    if (busy || [...text].length > ROW_MAX) return;
    if (!dirty && !theirs) return close(next);
    setBusy(true);
    setFailure("");
    try {
      await writing.write(reference, "description", text.trim() || null, theirs?.version ?? version, `Description of ${column.name} saved`);
      close(next);
    } catch (error) {
      await clash(error).catch((again: unknown) => setFailure(messageOf(again)));
    } finally {
      setBusy(false);
    }
  };
  return {
    text, setText, theirs, failure, refused, busy, save,
    cancel: () => askToLeave(() => close(false)),
    take: () => {
      setVersion(theirs!.version);
      setTheirs(null);
      void writing.refresh();
      close(false);
    },
  };
}

function Problem({ theirs, failure, refused }: Pick<ReturnType<typeof useColumnText>, "theirs" | "failure" | "refused">) {
  const name = useName(theirs?.by) ?? theirs?.by ?? "Someone";
  if (theirs) return <p role="alert" className="text-destructive wrap-anywhere"><bdi>{name}</bdi> changed this in the meantime: “{theirs.text}”</p>;
  if (refused) return <p role="alert" className="text-destructive">You no longer have permission to edit the catalog. Copy your text and contact an administrator for access.</p>;
  return failure ? <p role="alert" className="text-destructive">The description could not be saved. {failure} Your text is kept.</p> : null;
}

function Length({ text }: { text: string }) {
  const n = [...text].length;
  if (n < ROW_MAX * COUNTED_FROM) return null;
  const over = n > ROW_MAX;
  return <p role={over ? "alert" : undefined} className={over ? "text-destructive" : "text-muted-foreground"}>{showNumber(n)} of {showNumber(ROW_MAX)} characters.{over && " Shorten it, or open the full editor."}</p>;
}

/** Describes a column in its own row. Ctrl+Enter saves it and goes on to the next one without a description. */
export function ColumnEditor(props: Props) {
  const { column, hasNext, onFull } = props;
  const { text, setText, theirs, failure, refused, busy, save, cancel, take } = useColumnText(props);
  const field = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    const el = field.current;
    el?.focus();
    el?.setSelectionRange(el.value.length, el.value.length);
  }, []);
  const key = (e: KeyboardEvent) => {
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
      e.preventDefault();
      if (!theirs) void save(hasNext);
    }
    if (e.key === "Escape") {
      e.stopPropagation();
      cancel();
    }
  };
  const label = theirs ? "Overwrite" : failure ? "Try again" : "Save";
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <Textarea ref={field} aria-label={`Description of ${column.name}`} value={text} onChange={(e) => setText(e.target.value)} onKeyDown={key} className="max-h-115" />
      <Length text={text} />
      <Problem theirs={theirs} failure={failure} refused={refused} />
      <div className="flex flex-wrap items-center gap-2">
        {!refused && <Button type="button" busy={busy && "Saving…"} onClick={() => void save(false)}>{label}</Button>}
        {theirs && <Button type="button" variant="outline" onClick={take}>Use their version</Button>}
        {!theirs && !refused && hasNext && <Button type="button" variant="outline" disabled={busy} onClick={() => void save(true)}>Save and go to next column without</Button>}
        <Button type="button" variant="ghost" disabled={busy} onClick={cancel}>Cancel</Button>
        <Button type="button" variant="link" className="px-1 md:ml-auto" disabled={busy} onClick={onFull}>Open full editor</Button>
      </div>
    </div>
  );
}
