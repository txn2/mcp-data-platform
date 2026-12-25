import { Copy } from "lucide-react";

import type { SourcePage } from "@/api/admin/hooks/webhookList";
import { Button } from "@/components/ui/button";
import { copyText } from "@/lib/copyLink";
import { formatBytes } from "@/lib/format";
import { plural } from "@/lib/values";
import { toAutomation } from "@/pages/automations/routes";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few } from "@/pages/connections/parts";
import { tableAt } from "../words";
import { Below, Known, Part, Row, Soft } from "./parts";
import type { FactOf } from "./senderFacts";

const FEW = 4;

interface Named { id: string; name: string }

const Links = ({ items, to, go }: { items: Named[]; to: (id: string) => string; go: (path: string) => void }) => (
  <Few items={items} few={FEW} idOf={(i) => i.id}>{(i) => <li className="py-0.5"><InnerLink to={to(i.id)} go={go}>{i.name}</InnerLink></li>}</Few>
);

function factsOf({ table, connection, events, bytes, automations, projects }: SourcePage, go: (path: string) => void): FactOf[] {
  return [
    ["Table", <><code className="text-code wrap-anywhere">{table}</code><Below>On the connection {connection}</Below></>],
    ["Stored", events ? `About ${plural(events, "event")}, ${formatBytes(bytes)}` : "Nothing yet"],
    automations.length ? [automations.length === 1 ? "Starts the automation" : "Starts the automations", <Links items={automations} to={(id) => toAutomation(id)} go={go} />] : ["Automations", "None starts with its events"],
    ...(projects.length ? [["Projects", <Links items={projects} to={(id) => `/projects/${encodeURIComponent(id)}`} go={go} />] as FactOf] : []),
  ];
}

/** Where the events are: the table that everybody queries, the files, and what starts with them. */
export function EventsCard({ source, filesAt, encrypted, go }: { source: SourcePage; /** Its folder in Resources, once that is known. */ filesAt?: string; encrypted: boolean; go: (path: string) => void }) {
  return (
    <Part title="The events">
      <Known facts={factsOf(source, go)} />
      <Row>
        <Button type="button" variant="outline" disabled={!source.events} onClick={() => go(tableAt(source.table))}>Open the table</Button>
        {filesAt && <Button type="button" variant="outline" onClick={() => go(filesAt)}>Show the files</Button>}
        <Button type="button" variant="link" onClick={() => copyText(source.table, "The table name", `${source.table} is copied`)}><Copy aria-hidden />Copy the table name</Button>
      </Row>
      {encrypted && <Soft>Protected answers are encrypted in the table.</Soft>}
    </Part>
  );
}
