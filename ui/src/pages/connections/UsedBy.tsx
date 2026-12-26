import { useState } from "react";

import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { useConnectionUses, type ConnectionUse, type ConnectionUses } from "@/api/admin/hooks/connectionPage";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { InnerLink } from "./InnerLink";
import { Few, Loaded, withCount } from "./parts";
import { sayHidden, sayUse } from "./uses";

const FEW = 6;
const SEARCHED = 8;

function UseLine({ use, go }: { use: ConnectionUse; go: (path: string) => void }) {
  // The server gives a page of the portal with its base.
  const path = use.href?.replace(/^\/portal(?=\/)/, "");
  return (
    <li className="border-b py-1.5 last:border-b-0">
      {path ? <InnerLink to={path} go={go} className="font-medium">{use.name}</InnerLink> : <span className="font-medium wrap-anywhere">{use.name}</span>}
      <span className="block wrap-anywhere text-muted-foreground">{sayUse(use)}</span>
    </li>
  );
}

function List({ uses, go }: { uses: ConnectionUses; go: (path: string) => void }) {
  const [text, setText] = useState("");
  const found = uses.data.filter((u) => `${u.name} ${sayUse(u)}`.toLowerCase().includes(text.trim().toLowerCase()));
  if (uses.total === 0) return <p>Nothing in this portal uses it.</p>;
  return (
    <div className="grid gap-2">
      {uses.data.length > SEARCHED && <SearchInput value={text} onChange={(e) => setText(e.target.value)} placeholder="Search what uses it" aria-label="Search what uses it" />}
      {found.length === 0 && uses.data.length > 0 && <p>Nothing matches.</p>}
      <Few items={found} few={FEW} label="Used by" idOf={(u) => `${u.kind}/${u.id}`}>{(u) => <UseLine use={u} go={go} />}</Few>
      {uses.hidden > 0 && <p className="text-xs text-muted-foreground">And {sayHidden(uses)}.</p>}
    </div>
  );
}

/** What stops working when the connection does. */
export function UsedBy({ connection, go }: { connection: ListedConnection; go: (path: string) => void }) {
  const uses = useConnectionUses(connection);
  return <SectionCard title={withCount("Used by", uses.data?.total)}><Loaded from={uses} what="What uses it">{(data) => <List uses={data} go={go} />}</Loaded></SectionCard>;
}
