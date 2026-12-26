import * as React from "react";
import { Ban, Library, Plug } from "lucide-react";

import { ofCatalog, ofConnection, useOperations, type OperationPage as Operations } from "@/api/apis/operations";
import { findCatalogs, findServices, useCatalogChoices, useServices, type CatalogChoice, type Service } from "@/api/apis/services";
import { PageTitle } from "@/components/patterns/PageTitle";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Loading, LoadingRows, NotLoaded, Note, Say } from "@/components/ui/say";
import type { PickItem } from "@/lib/picker";
import { plural } from "@/lib/values";
import { useConnectionUse } from "./connectionUse";
import { OperationsView } from "./operations/OperationsView";
import { Topics } from "./operations/Topics";
import { UsedByCard } from "./operations/UsedByCard";
import { useOperationsAddress } from "./operations/useOperationsAddress";

export type ApisScope = "portal" | "admin";

interface PageProps {
  scope?: ApisScope;
  currentPath: string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
}

const PARAM: Record<ApisScope, string> = { portal: "connection", admin: "catalog" };
const INTRO: Record<ApisScope, string> = { portal: "What the connected services can do.", admin: "What each API catalog describes, and what uses it." };

const serviceItem = ({ name, description, listed, operations }: Service): PickItem =>
  ({ id: name, name, icon: Plug, words: description, detail: [description, listed ? plural(operations, "operation") : "Operations not listed"].filter(Boolean).join(". ") });
const catalogItem = ({ id, name, version, operations }: CatalogChoice): PickItem =>
  ({ id, name: version ? `${name}, version ${version}` : name, icon: Library, detail: plural(operations, "operation") });

const findItems = {
  portal: async (text: string, signal: AbortSignal) => { const { items, total } = await findServices(text, signal); return { items: items.map(serviceItem), total }; },
  admin: async (text: string, signal: AbortSignal) => { const { items, total } = await findCatalogs(text, signal); return { items: items.map(catalogItem), total }; },
};

/** What the page can be about: connections for everyone, API catalogs for an administrator. */
function useChoices(scope: ApisScope) {
  const services = useServices(scope === "portal");
  const catalogs = useCatalogChoices(scope === "admin");
  const read = scope === "portal" ? services : catalogs;
  const load: "" | "loading" | "failed" = read.isError ? "failed" : read.isPending ? "loading" : "";
  const items = scope === "portal" ? services.data?.items.map(serviceItem) : catalogs.data?.items.map(catalogItem);
  const serviceOf = (id: string) => services.data?.items.find((s) => s.name === id);
  return { items, load, serviceOf, onAgain: () => void read.refetch() };
}

/** The operations of a connected service, or of an API catalog (#3424, #3425). */
export function ApisPage({ scope = "portal", currentPath, onNavigate }: PageProps) {
  const { items, load, serviceOf, onAgain } = useChoices(scope);
  const query = new URLSearchParams(/\?([^#]*)/.exec(currentPath)?.[1]);
  const chosen = query.get(PARAM[scope]) || items?.[0]?.id;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <div><PageTitle>APIs</PageTitle><p className="text-muted-foreground">{INTRO[scope]}</p></div>
      {chosen && items?.length ? <Chosen key={chosen} scope={scope} id={chosen} items={items} service={serviceOf(chosen)} currentPath={currentPath} onNavigate={onNavigate} /> : <NoneYet scope={scope} load={load} onAgain={onAgain} onNavigate={onNavigate} />}
    </div>
  );
}

/** Nothing to choose from: not there yet, not read, or none at all. */
function NoneYet({ scope, load, onAgain, onNavigate }: { scope: ApisScope; load: "" | "loading" | "failed"; onAgain: () => void; onNavigate: PageProps["onNavigate"] }) {
  if (load === "loading") return <Loading label="Loading"><div className="rounded-lg border bg-card p-3.5"><LoadingRows rows={8} /></div></Loading>;
  if (load === "failed") return <NotLoaded what={scope === "admin" ? "The catalogs" : "The connections"} onRetry={onAgain} />;
  return <NoChoice scope={scope} onNavigate={onNavigate} />;
}

function NoChoice({ scope, onNavigate }: { scope: ApisScope; onNavigate: PageProps["onNavigate"] }) {
  if (scope === "admin") return <Say icon={Library} title="There is no API catalog yet" actions={<Button type="button" onClick={() => onNavigate("/admin/api-catalogs")}>Go to API catalogs</Button>}>A catalog holds the description that a vendor publishes of its API. Without one, operations cannot be listed.</Say>;
  return <Say icon={Plug} title="You cannot use a connection to an API yet">Ask an administrator for access, and name the service that you need.</Say>;
}

/** One that is not among the first of the list, by what its own page says. */
const itemOf = (id: string, page?: Operations): PickItem =>
  (page?.service ? serviceItem({ ...page.service, kind: "api", operations: page.all }) : { id, name: id, icon: Plug });

function opOf(query: URLSearchParams) {
  const id = query.get("op");
  return id ? { id, spec: query.get("spec") ?? "" } : null;
}

function Chosen({ scope, id, items, service, currentPath, onNavigate }: PageProps & { scope: ApisScope; id: string; items: PickItem[]; service?: Service }) {
  const admin = scope === "admin";
  const source = React.useMemo(() => (admin ? ofCatalog(id) : ofConnection(id)), [admin, id]);
  const query = new URLSearchParams(/\?([^#]*)/.exec(currentPath)?.[1]);
  const route = /^[^?#]*/.exec(currentPath)![0];
  const op = opOf(query);
  const at = useOperationsAddress(currentPath, onNavigate, {
    op,
    to: (one, next) => {
      next.set(PARAM[scope], id);
      next.delete("op");
      next.delete("spec");
      if (one?.spec) next.set("spec", one.spec);
      if (one) next.set("op", one.id);
      return `${route}?${next}`;
    },
  });
  const all = useOperations(source, { q: "", does: "" });
  const use = useConnectionUse(id);
  const known = items.find((i) => i.id === id) ?? itemOf(id, all.data);
  const choose = (next: string | null) => next && next !== id && onNavigate(`${route}?${new URLSearchParams({ [PARAM[scope]]: next })}`);
  return (
    <>
      <div className={op ? "max-lg:hidden" : undefined}>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-x-3 gap-y-1 md:grid-cols-[minmax(17rem,22rem)_minmax(0,1fr)] md:items-end">
          <PickOneField required label={admin ? "API catalog" : "Connection"} value={id} onChange={choose} known={[{ ...known, detail: undefined }]} source={{ word: admin ? ["catalog", "catalogs"] : ["connection", "connections"], placeholder: "Search by name or description", search: findItems[scope] }} />
          <About now={all.data?.service} listed={service} />
        </div>
      </div>
      <Within scope={scope} page={all.data} failed={all.isError} onAgain={() => void all.refetch()} onOpenCatalog={() => onNavigate(`/admin/api-catalogs/${encodeURIComponent(id)}`)}>
        <OperationsView
          source={source} at={at} example="returns" vendor onNavigate={onNavigate}
          gone="The vendor may have removed or renamed it, or your access has changed."
          use={admin ? undefined : use} showsSaved={!admin} showsPart={new Set(all.data?.groups.map((g) => g.under)).size > 1}
          usedBy={admin ? (one) => <UsedByCard key="used" catalog={id} op={one} onNavigate={onNavigate} /> : undefined}
          start={<Topics source={source} hrefOf={at.hrefOf} onOpen={at.onOpen} onTopic={(q) => at.onLook({ q, does: "" })} />}
        />
      </Within>
    </>
  );
}

type Said = Pick<Service, "description" | "url">;
/** What the service is, and where it answers: from the list until its operations are read. */
function About({ now, listed }: { now?: Said; listed?: Said }) {
  const service = now ?? listed;
  if (!service?.description && !service?.url) return null;
  return (
    <div className="grid min-h-control content-center text-xs">
      {service.description && <p className="line-clamp-2 wrap-anywhere" title={service.description}>{service.description}</p>}
      {service.url && <p className="wrap-anywhere text-muted-foreground">{service.url}</p>}
    </div>
  );
}

/** The operations, or why there are none to show. */
function Within({ scope, page, failed, onAgain, onOpenCatalog, children }: { scope: ApisScope; page?: Operations; failed: boolean; onAgain: () => void; onOpenCatalog: () => void; children: React.ReactNode }) {
  if (failed) return <NotLoaded what="The operations" onRetry={onAgain} />;
  if (page && page.all === 0) return <None scope={scope} page={page} onOpenCatalog={onOpenCatalog} />;
  return <>{page && page.unread.length > 0 && <Unread scope={scope} parts={page.unread} />}{children}</>;
}

/** A part that could not be read may be why there are none. */
const NoOperations = ({ page, onOpenCatalog }: { page: Operations; onOpenCatalog: () => void }) => (
  <>
    {page.unread.length > 0 && <Unread scope="admin" parts={page.unread} />}
    <Say icon={Library} title="This catalog has no operations" actions={<Button type="button" onClick={onOpenCatalog}>Open the catalog</Button>}>Add a description of the API to it, or check that the one it has names addresses.</Say>
  </>
);

function None({ scope, page, onOpenCatalog }: { scope: ApisScope; page: Operations; onOpenCatalog: () => void }) {
  if (scope === "admin") return <NoOperations page={page} onOpenCatalog={onOpenCatalog} />;
  if (page.unread.length > 0) return <Unread scope={scope} parts={page.unread} />;
  if (page.service && !page.service.listed) return <Say icon={Plug} title="The operations of this service are not listed">Nobody has added a description of it yet. An administrator can add the one that the vendor publishes. Calls with a known address work already.</Say>;
  if (page.moreNotAllowed) return <Say icon={Ban} title="You may not use any operation of this service">The rules of your persona allow none of its operations. An administrator can change that.</Say>;
  return <Say icon={Plug} title="This service has no operations">Its description names none. An administrator can look at the API catalog of this connection.</Say>;
}

const NAMED = 5;

function Unread({ scope, parts }: { scope: ApisScope; parts: Operations["unread"] }) {
  const one = parts.length === 1;
  const names = parts.slice(0, NAMED).map((p) => `“${p.name}”`).join(", ") + (parts.length > NAMED ? ` and ${parts.length - NAMED} more` : "");
  return (
    <Note tone="warn">
      <b>{one ? "One part" : `${parts.length} parts`} of this API {one ? "is" : "are"} missing here: {names}.</b>{" "}
      {scope === "admin" ? parts.slice(0, NAMED).map((p) => p.reason && (one ? p.reason : `“${p.name}”: ${p.reason}`)).filter(Boolean).join(" ") : `${one ? "Its description" : "Their descriptions"} could not be read. An administrator can correct ${one ? "it" : "them"}.`}
    </Note>
  );
}
