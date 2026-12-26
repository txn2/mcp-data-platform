import { useEffect } from "react";
import { Cable } from "lucide-react";

import { useSourceName, useStoreConnections, type StoreConnection } from "@/api/admin/hooks/webhookEditor";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { TextField } from "@/components/ui/text-field";
import { Fact, Facts } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import type { PickItem, PickSource } from "@/lib/picker";
import { useDebounced } from "@/lib/useDebounced";
import { addressOf } from "../words";
import { tidySourceName, wrongSourceName } from "./checks";
import { useSourceEditor } from "./context";
import { CheckStore } from "./CheckStore";
import { Card, Code } from "./parts";

/** What the server says of the name, once the typing has paused. */
function useName(name: string, connection: string) {
  const settled = useDebounced(name, 350);
  const { data } = useSourceName(settled && wrongSourceName(settled) === "" ? settled : "", connection);
  return settled === name ? data : undefined;
}

function sayTaken(name: string, reason = ""): string {
  return /table/i.test(reason) ? `A table with the name for “${name}” already exists. Choose another name.` : `A source named “${name}” already exists. Choose another name.`;
}

function NameField() {
  const { draft, set, kind } = useSourceEditor();
  const { name } = draft;
  const answer = useName(name, draft.connection);
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2">
      <TextField
        label="Name" required max={63} example="shop-orders" help="The name cannot be changed later." value={name} onChange={(name) => set({ name: tidySourceName(name) })}
        check={wrongSourceName} error={answer?.available === false ? sayTaken(name, answer.reason) : undefined}
      />
      {answer?.available && (
        <Facts>
          {kind === "http" && <Fact label="URL for the sender"><Code>{addressOf(name)}</Code></Fact>}
          {answer.table && <Fact label="Table name"><Code>{answer.table}</Code></Fact>}
        </Facts>
      )}
    </div>
  );
}

const itemOf = (c: StoreConnection): PickItem => ({ id: c.name, name: c.name, detail: c.description?.split("\n")[0], icon: Cable, reason: c.can_store ? undefined : `Cannot store events: ${c.why ?? "unknown reason"}` });

const NoneYet = () => (
  <Note tone="warn" title="No connection can store events.">
    A Trino connection can store events if its scratch catalog can read the files of the portal and allows register_partition, and if its user can call procedures. Test the connection to see what is missing.
    <div><Button asChild variant="link" className="px-0"><a href={inBase("/admin/connections?f.kind=trino")} target="_blank" rel="noreferrer">Open connections in a new tab</a></Button></div>
  </Note>
);

function StoreField() {
  const { draft, set } = useSourceEditor();
  const { data, isPending, isError, refetch } = useStoreConnections();
  const usable = data?.filter((c) => c.can_store);
  const only = usable?.length === 1 ? usable[0]!.name : "";
  useEffect(() => { if (only && !draft.connection) set({ connection: only }); }, [only, draft.connection, set]);
  const source: PickSource = { word: ["connection", "connections"], placeholder: "Search connections", items: data?.map(itemOf), loading: isPending, failed: isError, onRetry: () => void refetch() };
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2">
      <PickOneField
        label="Connection for the table" required missing="Choose a connection." help="Everyone who can query this connection can query the events. The connection cannot be changed later."
        source={source} known={draft.connection ? [{ id: draft.connection, name: draft.connection, icon: Cable }] : []} value={draft.connection || null} onChange={(connection) => set({ connection: connection ?? "" })}
      />
      {usable?.length === 0 && <NoneYet />}
      {draft.connection && <CheckStore key={draft.connection} connection={draft.connection} />}
    </div>
  );
}

/** The name of a new source and where its table is, or what is fixed of a saved one. */
export function NameCard() {
  const { isNew, saved } = useSourceEditor();
  if (isNew || !saved) return <Card title="Name"><NameField /><StoreField /></Card>;
  const { name, table, connection, path, config } = saved;
  return (
    <Card title="Source">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
        <Facts>
          <Fact label="Name"><span className="wrap-anywhere">{name}</span></Fact>
          {path && <Fact label="URL"><Code>{addressOf(name)}</Code></Fact>}
          <Fact label="Table"><Code>{table}</Code>, connection {connection}</Fact>
          <Fact label="Files">{config.persona ? `Available to the persona ${config.persona} in Resources` : "Available to administrators in Resources"}</Fact>
        </Facts>
        <p className="text-xs text-muted-foreground">These settings cannot be changed.</p>
      </div>
    </Card>
  );
}
