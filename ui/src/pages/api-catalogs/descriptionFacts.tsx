import { useState, type ReactNode } from "react";
import { Pencil } from "lucide-react";

import type { ApiDescription, OneCatalog } from "@/api/admin/hooks/apiCatalogs";
import { Button, IconButton } from "@/components/ui/button";
import { SideFact } from "@/components/ui/detail-fact";
import { SideCard } from "@/components/ui/detail-parts";
import { CopyId, When } from "@/components/ui/values";
import { sayCount } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { EditDescription } from "./DescriptionForms";
import { withStart } from "./startOfPath";
import { operationsPage, SOURCES } from "./words";

const LONG = 300;

function Summary({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  const cut = text.length > LONG + 100;
  return (
    <div>
      <p className="whitespace-pre-line wrap-anywhere">{cut && !all ? `${text.slice(0, LONG)}…` : text}</p>
      {cut && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all"}</Button>}
    </div>
  );
}

const CODE = "font-mono text-code";
const Start = ({ of: d }: { of: ApiDescription }) => (d.base_path ? <><code className={CODE}>{d.base_path}</code>, for example <code className={CODE}>{withStart(d.base_path, d.says.example)}</code></> : <>As the description says</>);

const Seen = ({ by: d }: { by: ApiDescription }) => (
  <SideCard>
    <h2 className="font-semibold">What assistants see</h2>
    <p className="font-semibold wrap-anywhere">{d.title}</p>
    {d.summary ? <Summary text={d.summary} /> : <p className="text-muted-foreground">Nothing more. The description of the vendor has no summary.</p>}
  </SideCard>
);

/** Where a description comes from, and what assistants read about it. In one column, `children` stand between the two. */
export function AboutDescription({ catalog, description: d, canChange, go, children }: { catalog: OneCatalog; description: ApiDescription; canChange: boolean; go: (path: string) => void; children?: ReactNode }) {
  const [editing, setEditing] = useState(false);
  const several = catalog.descriptions > 1;
  const rest = d.format !== "graphql";
  // A schema from a file has nothing that could be set.
  const settable = canChange && (rest || d.source === "url");
  return (
    <>
      <SideCard>
        <div className="flex items-center justify-between gap-2">
          <h2 className="font-semibold">About</h2>
          {settable && <IconButton label="Edit the API description" size="icon-sm" onClick={() => setEditing(true)}><Pencil aria-hidden /></IconButton>}
        </div>
        {several && <SideFact label="Name"><CopyId id={d.name} what="the name" whole /></SideFact>}
        <SideFact label="Source">{SOURCES[d.source]}</SideFact>
        {d.url && <SideFact label="Web address"><CopyId id={d.url} what="the web address" whole /></SideFact>}
        <SideFact label="Format">{d.says.format}</SideFact>
        <SideFact label="Operations">{sayCount(d.operations)}{d.operations > 0 && <> <InnerLink inText to={operationsPage(catalog.id)} go={go}>See them</InnerLink></>}</SideFact>
        {rest && <SideFact label="Start of every path"><Start of={d} /></SideFact>}
        <SideFact label="In use since"><When at={d.in_use_since} /></SideFact>
      </SideCard>
      {children}
      {rest && <Seen by={d} />}
      {editing && <EditDescription catalog={catalog} description={d} onClose={() => setEditing(false)} />}
    </>
  );
}
