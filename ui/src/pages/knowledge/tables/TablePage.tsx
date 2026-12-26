import { useState } from "react";

import { useCatalogTable, type CatalogTable } from "@/api/portal/hooks/catalogTables";
import { useNames } from "@/api/portal/hooks/names";
import { columnRef } from "@/lib/entityRefs";
import { useAuthStore } from "@/stores/auth";
import { isOperation, partPath, placeOf, typeWord } from "../parts/catalogPlaces";
import type { KnowledgePageProps, Navigate } from "../parts/KnowledgeFrame";
import { listOf } from "../parts/listOf";
import { MentionedIn } from "../parts/MentionedIn";
import { loadOf, ThingPage, upTo, type ThingPageProps } from "../parts/ThingPage";
import { useCatalogWriting, type CatalogWriting } from "../parts/useCatalogWriting";
import { AboutTable } from "./AboutTable";
import { ColumnsCard } from "./ColumnsCard";
import { ConnectedCard } from "./ConnectedCard";
import { NotesCard } from "./NotesCard";
import { SchemaCard } from "./SchemaCard";
import { TableHistory } from "./TableHistory";
import { Description, Gone, TableButtons } from "./TableShown";
import { TableWriting, type WritingTarget } from "./TableWriting";
import { namesIn } from "./words";

const CLOSED = "The address is not complete, or it is on a connection that you do not have access to. An administrator can give you access to a connection.";
const CLOSED_ADMIN = "The address is not complete, or it is on a connection that your persona does not have. You can change that in Admin, under Personas.";

interface Shared {
  table: CatalogTable;
  nameOf: (value: string) => string;
  writing: CatalogWriting;
  onNavigate: Navigate;
}

function Main({ at, onWrite, ...shared }: Shared & { /** The column that the address names. */ at?: string; onWrite: (target: WritingTarget) => void }) {
  const { table, onNavigate } = shared;
  const operation = isOperation(table.type);
  return (
    <>
      {(!operation || table.columns.length > 0) && <ColumnsCard {...shared} at={at} onFull={(name) => onWrite({ what: "column", name })} />}
      {table.schema_document && <SchemaCard reference={table.schema_document} />}
      <NotesCard {...shared} onWrite={(note) => onWrite({ what: "note", note })} />
      {!operation && <ConnectedCard table={table} onNavigate={onNavigate} />}
    </>
  );
}

function Written({ target, onDone, table, nameOf, writing }: Omit<Shared, "onNavigate"> & { target: WritingTarget; onDone: () => void }) {
  const shared = { nameOf, writing };
  return (
    <>
      <TableWriting table={table} {...shared} target={target} onDone={onDone} />
      {target.what === "column" && <TableHistory {...shared} reference={columnRef(table.reference, target.name)} title="History of this column" writable={table.writable} />}
    </>
  );
}

function Shown({ table, currentPath, onNavigate, page }: KnowledgePageProps & { table: CatalogTable; page: Pick<ThingPageProps, "up" | "word" | "onAgain" | "gone"> }) {
  const [target, setTarget] = useState<WritingTarget | null>(null);
  const people = useNames((table.aspects.owners ?? []).map((o) => o.owner));
  const shared: Shared = { table, nameOf: namesIn(table, people), writing: useCatalogWriting(), onNavigate };
  const { connection, path } = placeOf(table.reference);
  const top = { ...page, name: table.name, line: <><span>{typeWord(table.type)} in <bdi>{connection}</bdi></span><span className="font-mono text-code wrap-anywhere">{path}</span></> };
  if (target) return <ThingPage {...top} first={<Written {...shared} target={target} onDone={() => setTarget(null)} />} />;
  const at = new URLSearchParams(/\?[^#]*/.exec(currentPath)?.[0]).get("column") ?? undefined;
  return (
    <ThingPage
      {...top}
      actions={<TableButtons table={table} onNavigate={onNavigate} onDescribe={() => setTarget({ what: "description" })} />}
      first={<><Gone table={table} onNavigate={onNavigate} /><Description text={table.aspects.description ?? ""} onNavigate={onNavigate} /></>}
      main={<Main {...shared} at={at} onWrite={setTarget} />}
      side={<><AboutTable {...shared} /><MentionedIn reference={table.reference} onNavigate={onNavigate} /><TableHistory reference={table.reference} nameOf={shared.nameOf} writing={shared.writing} writable={table.writable} /></>}
    />
  );
}

/** One table or API operation: what it holds, what its columns mean, and who looks after it (#3343). */
export function TablePage({ reference, currentPath, onNavigate }: KnowledgePageProps & { reference: string }) {
  const { data: table, error, refetch } = useCatalogTable(reference);
  const admin = useAuthStore((s) => s.isAdmin());
  const list = listOf(partPath("tables"), currentPath);
  const page = { up: upTo(onNavigate, "Tables", list), word: "table", onAgain: () => void refetch(), gone: { text: admin ? CLOSED_ADMIN : CLOSED, go: "Go to all tables" } };
  if (!table) return <ThingPage {...page} name="" load={loadOf(false, error)} />;
  // Another table starts with nothing written, searched or opened.
  return <Shown key={table.reference} table={table} currentPath={currentPath} onNavigate={onNavigate} page={page} />;
}
