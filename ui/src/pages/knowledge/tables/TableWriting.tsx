import type { ContextDocument } from "@/api/portal/catalog";
import { readTable, versionOf, writeParts, type CatalogTable, type PartVersions } from "@/api/portal/hooks/catalogTables";
import { ApiError } from "@/api/portal/client";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { TextField } from "@/components/ui/text-field";
import { columnRef } from "@/lib/entityRefs";
import { dropDraft, readDraft } from "@/lib/drafts";
import { chosenItem, TAGS, TERMS } from "../parts/definitionSource";
import type { CatalogWriting } from "../parts/useCatalogWriting";
import { Writing, type Based } from "../parts/Writing";
import { columnDraft } from "./ColumnEditor";
import { useWordSource } from "./TableForms";
import { REFUSED, TEXT_MAX, WHO_READS } from "./words";

/** What is written: the description, one column, or a note. A note without an id is a new one. */
export type WritingTarget = { what: "description" } | { what: "column"; name: string } | { what: "note"; note: ContextDocument | null };

interface TargetProps {
  table: CatalogTable;
  nameOf: (value: string) => string;
  writing: CatalogWriting;
  onDone: () => void;
}

const SAVED = "Saved. Assistants use it from now on";
const MARKS_MAX = 50;
const shared = { who: WHO_READS, max: TEXT_MAX, refused: REFUSED };

interface Text {
  text: string;
}

const describedIn = (table: CatalogTable): Based<Text> => ({ value: { text: table.aspects.description ?? "" }, versions: { description: versionOf(table.versions, "description") } });

function DescriptionWriting({ table, writing, onDone }: TargetProps) {
  return (
    <Writing<Text>
      {...shared}
      title={table.aspects.description ? <>Edit “{table.name}”</> : <>Describe “{table.name}”</>}
      label="What it holds"
      word="description"
      draftKey={`table:${table.reference}`}
      start={describedIn(table)}
      onRead={async () => describedIn(await readTable(table.reference))}
      onSend={({ text }, based) => writing.write(table.reference, "description", text.trim() || null, based.versions.description!, SAVED)}
      onDone={onDone}
    />
  );
}

interface ColumnText extends Text {
  tags: string[];
  terms: string[];
}

const COLUMN_PARTS = ["description", "tags", "glossary_terms"] as const;

function columnIn(table: CatalogTable, name: string): Based<ColumnText> {
  const aspects = table.columns.find((c) => c.name === name)?.aspects ?? {};
  const versions: PartVersions = table.column_versions?.[name] ?? {};
  return {
    value: { text: aspects.description ?? "", tags: aspects.tags ?? [], terms: aspects.glossary_terms ?? [] },
    versions: Object.fromEntries(COLUMN_PARTS.map((part) => [part, versionOf(versions, part)])),
  };
}

const partsOf = ({ text, tags, terms }: ColumnText) => ({ description: text.trim() || null, tags: tags.length ? tags : null, glossary_terms: terms.length ? terms : null }) as Parameters<typeof writeParts>[1];

function ColumnWriting({ table, nameOf, writing, onDone, name }: TargetProps & { name: string }) {
  const reference = columnRef(table.reference, name);
  const start = columnIn(table, name);
  // What was typed in the row goes on here.
  const row = columnDraft(table.reference, name);
  const typed = readDraft<string>(row)?.value;
  const known = start.value.terms.map((id) => chosenItem("glossary_term", id, nameOf(id)));
  const send = async (value: ColumnText, based: Based<ColumnText>) => {
    const { versions } = await writeParts(reference, partsOf(value), based.versions);
    dropDraft(row);
    const now = Object.fromEntries(COLUMN_PARTS.map((part) => [part, versionOf(versions, part)]));
    writing.said(SAVED, () => writeParts(reference, partsOf(based.value), now));
  };
  return (
    <Writing<ColumnText>
      {...shared}
      title={<>Edit “{name}”</>}
      label="What it means"
      word="column"
      draftKey={`full-column:${reference}`}
      start={start}
      typed={typed === undefined ? undefined : { ...start.value, text: typed }}
      onRead={async () => columnIn(await readTable(table.reference), name)}
      read={({ text, tags, terms }) => [text, tags.length && `Tags: ${tags.join(", ")}`, terms.length && `Terms: ${terms.map(nameOf).join(", ")}`].filter(Boolean).join("\n\n")}
      onSend={send}
      onDone={onDone}
      after={({ tags, terms }, change) => (
        <>
          <PickManyField label="Tags" source={TAGS} value={tags} known={tags.map((t) => chosenItem("tag", t, t))} onChange={(ids) => change({ tags: ids })} max={MARKS_MAX} />
          <PickManyField label="Terms" source={TERMS} value={terms} known={known} onChange={(ids) => change({ terms: ids })} max={MARKS_MAX} />
        </>
      )}
    />
  );
}

interface NoteText extends Text {
  title: string;
  heading: string;
}

const TITLE_MAX = 200;
const CONFLICT = 409;
const noteText = (note: ContextDocument | null): NoteText => ({ title: note?.title ?? "", heading: note?.category ?? "", text: note?.content ?? "" });

/** The note as it is stored. The one it was based on is sent beside it, so a change made meanwhile is seen. */
const storedNote = ({ title, heading, text }: NoteText, was: ContextDocument | null): ContextDocument => ({ ...was, id: was?.id ?? crypto.randomUUID(), title: title.trim(), category: heading || undefined, content: text });

function NoteWriting({ table, writing, onDone, note }: TargetProps & { note: ContextDocument | null }) {
  const headings = useWordSource("headings");
  const send = async (value: NoteText, based: Based<NoteText>) => {
    const was = note && storedNote(based.value, note);
    const item = storedNote(value, note);
    const change = { reference: table.reference, aspect: "context_documents", item } as const;
    await writing.change(was ? { ...change, action: "set", was } : { ...change, action: "add" }, SAVED);
  };
  return (
    <Writing<NoteText>
      {...shared}
      title={note ? <>Edit “{note.title}”</> : "New note"}
      label="What assistants should know"
      word="note"
      draftKey={`note:${table.reference}:${note?.id ?? "new"}`}
      start={{ value: noteText(note), versions: {} }}
      fresh={!note}
      save={note ? "Save" : "Create the note"}
      onRead={note ? async () => {
        const now = (await readTable(table.reference)).aspects.context_documents?.find((d) => d.id === note.id);
        if (!now) throw new ApiError(CONFLICT, "Somebody deleted this note while you were writing.");
        return { value: noteText(now), versions: {} };
      } : undefined}
      read={({ title, heading, text }) => [title, heading, text].filter(Boolean).join("\n\n")}
      onSend={send}
      onDone={onDone}
      before={({ title }, change) => <TextField label="Title" required missing="Give the note a title." max={TITLE_MAX} value={title} onChange={(v) => change({ title: v })} example="How to add up amounts" />}
      after={({ heading }, change) => <PickOneField label="Heading" help="Notes with the same heading are grouped. Optional." source={headings} value={heading || null} known={heading ? [{ id: heading, name: heading }] : []} onChange={(id) => change({ heading: id ?? "" })} />}
    />
  );
}

/** Where a description, a column or a note is written in full. */
export function TableWriting({ target, ...props }: TargetProps & { target: WritingTarget }) {
  if (target.what === "column") return <ColumnWriting {...props} name={target.name} />;
  if (target.what === "note") return <NoteWriting {...props} note={target.note} />;
  return <DescriptionWriting {...props} />;
}
