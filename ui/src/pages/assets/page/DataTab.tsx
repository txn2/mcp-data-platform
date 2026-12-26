import { useState } from "react";
import { Zap } from "lucide-react";

import { useAssetRefs } from "@/api/portal/hooks/assetRefs";
import { useAssetProvenance } from "@/api/portal/hooks/provenance";
import { FactCard } from "@/components/reading/FactCard";
import { Few } from "@/components/reading/Few";
import { TablesCard } from "@/components/tables/TablesCard";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { NotLoaded, Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { plural, sayDuration } from "@/lib/values";
import { mySessionPath } from "@/pages/activity/routes";
import type { Navigate } from "../parts/AssetsFrame";
import { CallSheet } from "./CallSheet";
import { callTitle, versionCalls, type OneCall, type VersionCalls } from "./calls";
import type { AssetThing } from "./thing";

/** Where the numbers come from, and how to ask them again. */
export function DataTab({ thing, onNavigate }: { thing: AssetThing; onNavigate: Navigate }) {
  const { id, asset, admin } = thing;
  return (
    <>
      <Sources thing={thing} onNavigate={onNavigate} />
      {!admin && <Live id={id} open={Boolean(thing.who?.link)} />}
      <TablesCard
        kind="asset"
        id={id}
        name={asset.name}
        contentType={asset.content_type}
        fileName={asset.s3_key?.split("/").pop()}
        noun="asset"
        version={asset.current_version}
        can={thing.boss}
        who="Only the owner or an administrator"
      />
    </>
  );
}

const MOST = 2;

/** All that is held of its queries, and how much of it came with the asset. */
function recorded({ provenance }: AssetThing["asset"]) {
  const { captures = [], captures_total = 0 } = provenance ?? {};
  return { held: captures.length, every: Math.max(captures_total, captures.length) };
}

/** The versions with their queries: the newest at once, the earlier ones as they are asked for. */
function useSources({ id, asset, admin, history }: AssetThing) {
  const { held, every: kept } = recorded(asset);
  const [asked, setAsked] = useState(false);
  const [shown, setShown] = useState(MOST);
  const rest = useAssetProvenance(id, held, asked, admin);
  const every = versionCalls({ ...asset.provenance }, rest.data?.pages.flatMap((p) => p.captures) ?? []);
  // Someone who only views it does not see its earlier versions, so not their queries.
  const all = history ? every : every.slice(0, 1);
  const total = history ? Math.max(kept, all.length) : all.length;
  const more = () => {
    setShown((n) => n + 10);
    if (shown + 10 < all.length || total <= held) return;
    if (!asked) setAsked(true);
    else if (rest.hasNextPage) void rest.fetchNextPage();
  };
  const some = total > all.length || all.some((v) => v.calls.length > 0);
  return { shown: some ? all.slice(0, shown) : [], some, left: some && !rest.isError ? total - shown : 0, more, rest };
}

/** The session a query was made in, for whoever may open it. */
function sessionPlace({ admin, mine }: AssetThing, session?: string): string {
  if (!session) return "";
  if (admin) return `/admin/sessions/${encodeURIComponent(session)}`;
  return mine ? mySessionPath(session) : "";
}

const NONE = "No queries were recorded for this asset. The content was written or uploaded, so ask the owner where the numbers come from.";
const SOME = "The queries and requests that produced this asset, newest version first.";

function Sources({ thing, onNavigate }: { thing: AssetThing; onNavigate: Navigate }) {
  const { shown, some, left, more, rest } = useSources(thing);
  const [open, setOpen] = useState<{ one: OneCall; version?: number } | null>(null);
  const place = sessionPlace(thing, open?.one.session);
  return (
    <FactCard title="Data sources">
      <p className="text-muted-foreground">{some ? SOME : NONE}</p>
      {shown.map((v) => <OneVersion key={v.key} of={v} can={thing.can} onOpen={(one) => setOpen({ one, version: v.version })} />)}
      {rest.isError && <NotLoaded small what="The earlier versions" onRetry={() => void rest.refetch()} />}
      {left > 0 && <Button type="button" variant="link" className="justify-self-start px-0" busy={rest.isFetching && "Loading…"} onClick={more}>Show {plural(Math.min(10, left), "earlier version")}</Button>}
      {open && <CallSheet one={open.one} version={open.version} owner={thing.asset.owner_email} onClose={() => setOpen(null)} onSession={place ? () => onNavigate(place) : undefined} />}
    </FactCard>
  );
}

function OneVersion({ of: { version, at, calls, cut }, can, onOpen }: { of: VersionCalls; can: boolean; onOpen: (one: OneCall) => void }) {
  return (
    <div className="grid gap-0.5">
      <h3 className="font-semibold">{version === undefined ? "Before versions were kept" : can ? `Version ${version}` : "The current version"} {at && <span className="font-normal text-muted-foreground"><When at={at} /></span>}</h3>
      {calls.length === 0 ? <p className="text-muted-foreground">No queries. Only the text or the layout was changed.</p> : (
        <Few of={calls} most={4} keyOf={(c) => c.key} label={version === undefined ? "Queries and requests" : `Queries and requests of version ${version}`}>{(c) => <CallLine one={c} onOpen={() => onOpen(c)} />}</Few>
      )}
      {cut && <p className="text-muted-foreground">More were made than are kept.</p>}
    </div>
  );
}

function CallLine({ one: { call }, onOpen }: { one: OneCall; onOpen: () => void }) {
  const failed = call.outcome === "error";
  const facts = [call.connection, failed ? "Failed" : call.duration_ms ? sayDuration(call.duration_ms) : ""].filter(Boolean).join(" · ");
  return (
    <div className="flex items-start gap-2 py-1.5">
      <div className="min-w-0 flex-1">
        <Button type="button" variant="link" className="h-auto min-h-control max-w-full justify-start px-0 text-left whitespace-normal" onClick={onOpen}><span className="line-clamp-2 wrap-anywhere">{callTitle(call)}</span></Button>
        <p className="mt-1 text-xs text-muted-foreground">{facts && `${facts} · `}<When at={call.timestamp} /></p>
      </div>
      {failed && <Badge variant="warning">Failed</Badge>}
    </div>
  );
}

/** What the page itself asks for when somebody opens it. */
function Live({ id, open }: { id: string; open: boolean }) {
  const live = useAssetRefs(id).data?.data.filter((r) => r.target_kind === "endpoint" || r.target_kind === "form") ?? [];
  if (live.length === 0) return null;
  const names = live.filter((r) => r.target_kind === "endpoint").map((r) => r.display_name || r.target_id);
  return (
    <FactCard title="Data loaded when the page opens">
      <ul className="divide-y">
        {live.map((r) => (
          <li key={r.target_id} className="flex items-start gap-2 py-1.5">
            <Zap aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
            <div className="min-w-0 wrap-anywhere">
              {r.display_name || r.target_id}
              <p className="text-xs text-muted-foreground">{r.target_kind === "form" ? "Form. What people send with it is kept" : "Endpoint. It runs with the permissions of the person who wrote it"}</p>
            </div>
          </li>
        ))}
      </ul>
      {open && names.length > 0 && <Note tone="warn" title={`People who open the public link do not see data from ${names.join(", ")}.`}>{names.length === 1 ? "It answers" : "They answer"} only people who are signed in.</Note>}
    </FactCard>
  );
}
