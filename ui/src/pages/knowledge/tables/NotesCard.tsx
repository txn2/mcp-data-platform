import { useState } from "react";
import { ChevronDown, ChevronRight, Pencil, Plus, Trash2 } from "lucide-react";

import type { ContextDocument } from "@/api/portal/catalog";
import type { CatalogTable } from "@/api/portal/hooks/catalogTables";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { isOperation } from "../parts/catalogPlaces";
import { Few } from "../parts/Few";
import { Long } from "../parts/Long";
import type { Navigate } from "../parts/KnowledgeFrame";
import { Part } from "../parts/ThingPage";
import type { CatalogWriting } from "../parts/useCatalogWriting";

const SHOWN = 6;

interface CardProps {
  table: CatalogTable;
  writing: CatalogWriting;
  /** Opens the editor for one, or for a new one. */
  onWrite: (note: ContextDocument | null) => void;
  onNavigate: Navigate;
}

function OneNote({ note, table, writing, onWrite, onNavigate }: CardProps & { note: ContextDocument }) {
  const [open, setOpen] = useState(false);
  const Sign = open ? ChevronDown : ChevronRight;
  const remove = () => void writing.takeOff({ reference: table.reference, aspect: "context_documents", item: note, was: note }, `“${note.title}” deleted`, "The note could not be deleted");
  return (
    <li className="flex items-start gap-2 border-t py-1.5 first:border-t-0">
      <div className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)]">
        <Button type="button" variant="link" className="-ml-1 h-auto min-h-control justify-self-start px-1 text-left whitespace-normal md:min-h-6" aria-expanded={open} onClick={() => setOpen(!open)}><Sign aria-hidden />{note.title}</Button>
        <span className="pl-5 text-xs text-muted-foreground">{note.category || "General"}</span>
        {open && <div className="py-2 pl-5"><Long><MarkdownRenderer content={note.content} bare onNavigate={onNavigate} /></Long></div>}
      </div>
      {table.writable && <ActionMenu label={`More actions for note ${note.title}`} groups={[[{ id: "edit", label: "Edit", icon: Pencil, onSelect: () => onWrite(note) }]]} destructive={[{ id: "delete", label: "Delete", icon: Trash2, onSelect: remove }]} />}
    </li>
  );
}

/** What assistants are told before they use the table. */
export function NotesCard(props: CardProps) {
  const { table, onWrite } = props;
  const notes = table.aspects.context_documents ?? [];
  if (notes.length === 0 && !table.writable) return null;
  return (
    <Part title={<span className="flex flex-wrap items-center justify-between gap-2"><span>Notes for assistants {notes.length > 0 && <span className="font-normal text-muted-foreground">{notes.length}</span>}</span>{table.writable && <Button type="button" variant="link" className="px-0" onClick={() => onWrite(null)}><Plus aria-hidden />Add note</Button>}</span>}>
      <p className="text-muted-foreground">Assistants read these notes before they use the {isOperation(table.type) ? "operation" : "table"}.</p>
      {notes.length > 0 && <Few items={notes} limit={SHOWN}>{(shown) => <ul>{shown.map((n) => <OneNote key={n.id} {...props} note={n} />)}</ul>}</Few>}
    </Part>
  );
}
