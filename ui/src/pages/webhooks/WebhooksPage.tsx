import { Database, Plus } from "lucide-react";

import { ApiError } from "@/api/admin/client";
import { useSourceTotal } from "@/api/admin/hooks/webhookList";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { Say } from "@/components/ui/say";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { PARTS, partPath, readPlace, type Part, type Place } from "./list/address";
import { RefusedTab } from "./list/RefusedTab";
import { RequestsTab } from "./list/RequestsTab";
import { ServersTab } from "./list/ServersTab";
import { SourcesTab } from "./list/SourcesTab";
import { NOT_HERE, PAGE } from "./words";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;

const ABOUT: Record<Part, string> = {
  sources: "A source receives events from another system, a mailbox, a database or a form. You can query the events as a table and use them to start automations.",
  requests: "Received events, rejected requests and response times.",
  refused: "Requests, messages and rows that a source rejected. Repeats less than a minute apart are shown as one row. The content is not stored.",
  servers: "Status of the servers that receive events.",
};

function Inside({ place, currentPath, onNavigate }: { place: Place; currentPath: string; onNavigate: Navigate }) {
  const show = (next: Partial<Place>) => onNavigate(partPath({ ...place, ...next }), { replace: true });
  const action = <Button type="button" onClick={() => onNavigate(`${PAGE}/new`)}><Plus aria-hidden />Add source</Button>;
  const props = { place, show, go: onNavigate, action };
  if (place.part === "sources") return <SourcesTab currentPath={currentPath} onNavigate={onNavigate} />;
  if (place.part === "refused") return <RefusedTab currentPath={currentPath} onNavigate={onNavigate} />;
  return place.part === "requests" ? <RequestsTab {...props} /> : <ServersTab {...props} />;
}

/** A server without a database, a storage or a Trino connection does not have these routes. */
const useNotHere = () => {
  const { error } = useSourceTotal();
  return error instanceof ApiError && (error.status === 404 || error.status === 503);
};

/** Where events come in from, whether each works, and what was refused (#3490). */
export function WebhooksPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const place = readPlace(currentPath);
  if (useNotHere()) {
    return <><PageHeader title="Webhooks" /><Say icon={Database} title="Webhooks are not set up">{NOT_HERE}</Say></>;
  }
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <PageHeader title="Webhooks" subtitle={ABOUT[place.part]} actions={<Button type="button" onClick={() => onNavigate(`${PAGE}/new`)}><Plus aria-hidden />Add source</Button>} />
      <Tabs value={place.part} onValueChange={(part) => onNavigate(partPath({ ...place, part: part as Part }))}>
        <TabsList aria-label="Webhook pages">
          {Object.entries(PARTS).map(([part, name]) => <TabsTrigger key={part} value={part}>{name}</TabsTrigger>)}
        </TabsList>
      </Tabs>
      <Inside place={place} currentPath={currentPath} onNavigate={onNavigate} />
    </div>
  );
}
