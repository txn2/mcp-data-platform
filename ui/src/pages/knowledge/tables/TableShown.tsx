import type { ReactNode } from "react";
import { Copy, Link, Pencil, Waypoints } from "lucide-react";

import type { CatalogTable } from "@/api/portal/hooks/catalogTables";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { ItemLink } from "@/components/ui/values";
import { copyLink, copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { sayDate, sayDateAndHour } from "@/lib/values";
import { graphPath } from "../graph/address";
import { isOperation, placeOf, thingPath } from "../parts/catalogPlaces";
import type { Navigate } from "../parts/KnowledgeFrame";
import { Long } from "../parts/Long";
import { Part } from "../parts/ThingPage";

// What stands at the top of a table's page: whether it is still there, what it
// holds, and what can be done with it.

/** The table is not where it was the last time that the portal looked. */
export function Gone({ table, onNavigate }: { table: CatalogTable; onNavigate: Navigate }) {
  const { removed_at: removed, scanned_at: scanned, live_reference: live } = table;
  if (!removed) return null;
  const { connection } = placeOf(table.reference);
  const path = live && thingPath(live);
  const word = isOperation(table.type) ? "operation" : "table";
  return (
    <Note tone="warn" title={`This ${word} no longer exists.`}>
      <p>
        When the portal last looked at <bdi>{connection}</bdi>{scanned && `, ${sayDateAndHour(new Date(scanned))}`}, it did not find this {word}. It was there until {sayDate(new Date(removed))}. It was renamed, moved or deleted. Its description and notes are kept.
        {path && <> The same {word} is on <bdi>{placeOf(live).connection}</bdi>: <ItemLink name="open that one" href={inBase(path)} onOpen={() => onNavigate(path)} /></>}
      </p>
    </Note>
  );
}

export function Description({ text, onNavigate }: { text: string; onNavigate: Navigate }) {
  return (
    <Part title="What it holds" quiet>
      {text ? <Long key={text}><MarkdownRenderer content={text} bare onNavigate={onNavigate} /></Long> : <p className="text-muted-foreground">No description yet.</p>}
    </Part>
  );
}

export function TableButtons({ table, onNavigate, onDescribe }: { table: CatalogTable; onNavigate: Navigate; onDescribe: () => void }): ReactNode {
  const described = Boolean(table.aspects.description);
  const { path } = placeOf(table.reference);
  const [label, what] = isOperation(table.type) ? ["Copy the address", "The address"] : ["Copy the name for a query", "The name"];
  return (
    <>
      {table.writable && <Button type="button" variant={described ? "outline" : "default"} onClick={onDescribe}><Pencil aria-hidden />{described ? "Edit" : "Describe it"}</Button>}
      <ActionMenu
        label="More for this table"
        groups={[[
          { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(thingPath(table.reference))) },
          { id: "name", label, icon: Copy, onSelect: () => copyText(path, what) },
          { id: "graph", label: "See how it is connected", icon: Waypoints, onSelect: () => onNavigate(graphPath(table.reference)) },
        ]]}
      />
    </>
  );
}
