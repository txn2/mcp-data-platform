import { House, LayoutGrid } from "lucide-react";

import { useFavorites, useMyDrafts, useRecents, type LibraryItem } from "@/api/portal/hooks/library";
import { useNames } from "@/api/portal/hooks/names";
import { useSharedSites } from "@/api/portal/hooks/sharedSites";
import { useWaiting, type WaitingResult } from "@/api/portal/hooks/waiting";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { Say } from "@/components/ui/say";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { libraryItemPath } from "@/lib/libraryPath";
import { sayMissing, sayWhyItWaits, WAITING_KINDS, waitingFrom, waitingId, waitingName, waitingPath } from "@/lib/waiting";
import { useAuthStore } from "@/stores/auth";
import { Folded, Nothing, Part, PartLink, Row, Rows, type Go } from "./Part";
import { SharedSites } from "./SharedSites";
import { LIBRARY_ICONS, sayChanged, sayOpened, sayStarred } from "./words";

const WAITING = 5;
const OPENED = 8;
const STARRED = 8;
const DRAFTS = "/assets?f.scope=mine&f.status=draft";

/** What a person has here: each part is a request of its own. */
function useHome() {
  // Somebody who is only shown other people's assets has no drafts.
  const { assets, external } = usePortalAccess();
  const owns = assets === "own" && !external;
  const parts = { waiting: useWaiting(WAITING), opened: useRecents(OPENED), starred: useFavorites(200), drafts: useMyDrafts(owns), sites: useSharedSites() };
  const held = [parts.waiting.data?.total, parts.opened.data?.length, parts.starred.data?.length, parts.sites.data?.length, owns ? parts.drafts.data?.total : 0];
  return { ...parts, owns, external, empty: held.every((n) => n === 0) };
}

/** The first page of the portal (#3305): what waits, and the way back to what a person works on. */
export function HomePage({ onNavigate }: { onNavigate: Go }) {
  const { waiting, opened, starred, drafts, sites, owns, external, empty } = useHome();
  const ownerOf = useOwners([...(opened.data ?? []), ...(starred.data ?? [])]);
  if (empty) return <><PageHeader title="Home" /><Empty guest={external} onNavigate={onNavigate} /></>;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <PageHeader title="Home" />
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
          <Waiting query={waiting} onNavigate={onNavigate} />
          <Part title="Opened last" query={opened} still="Your recent items are not lost.">
            {(items) => items.length === 0 ? <Nothing>What you open is listed here, so that you find it again.</Nothing> : (
              <Rows>
                {items.map((it) => <Row key={`${it.kind}-${it.id}`} icon={LIBRARY_ICONS[it.kind]} name={it.name} line={sayOpened(it, ownerOf(it))} at={it.at} to={libraryItemPath(it)} onNavigate={onNavigate} />)}
              </Rows>
            )}
          </Part>
        </div>
        <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
          <Part title="Favorites" query={starred} still="Your stars are not lost.">
            {(items) => items.length === 0 ? <Nothing>Press the star beside a name to keep it here.</Nothing> : (
              <Folded items={items} first={STARRED} show={(it) => <Row key={`${it.kind}-${it.id}`} icon={LIBRARY_ICONS[it.kind]} name={it.name} line={sayStarred(it, ownerOf(it))} to={libraryItemPath(it)} onNavigate={onNavigate} />} />
            )}
          </Part>
          {owns && (
            <Part title="My drafts" query={drafts} still="Your drafts are not lost." link={drafts.data?.total ? <PartLink to={DRAFTS} onNavigate={onNavigate}>All drafts</PartLink> : undefined}>
              {({ items, total }) => items.length === 0 ? <Nothing>No drafts. A draft is an asset you have not finished.</Nothing> : (
                <>
                  <Rows>{items.map((a) => <Row key={a.id} icon={LayoutGrid} name={a.name} line={sayChanged(a.updated_at).replace("changed", "Changed")} to={`/assets/${a.id}`} onNavigate={onNavigate} />)}</Rows>
                  {total > items.length && <PartLink to={DRAFTS} onNavigate={onNavigate}>{total - items.length} more in Assets, drafts</PartLink>}
                </>
              )}
            </Part>
          )}
          <SharedSites query={sites} />
        </div>
      </div>
    </div>
  );
}

/** Whose an item is: "Yours", or a name. */
function useOwners(items: LibraryItem[]) {
  const me = useAuthStore((s) => s.user?.email ?? "").toLowerCase();
  const names = useNames(items.map((it) => it.owner_email));
  return ({ owner_email = "" }: LibraryItem) => {
    const owner = owner_email.toLowerCase();
    return owner && owner === me ? "Yours" : (names[owner] ?? owner_email);
  };
}

function Waiting({ query, onNavigate }: { query: ReturnType<typeof useWaiting>; onNavigate: Go }) {
  const names = useNames((query.data?.data ?? []).map(waitingFrom));
  const rest = (query.data?.total ?? 0) - (query.data?.data.length ?? 0);
  const inbox = "/feedback#waiting";
  return (
    <Part<WaitingResult>
      title="Waiting for you"
      count={query.data?.total}
      query={query}
      still="Your Inbox may still open."
      link={<PartLink to={inbox} onNavigate={onNavigate}>Open Inbox</PartLink>}
      more={rest > 0 && <PartLink to={inbox} onNavigate={onNavigate}>{rest} more in your Inbox</PartLink>}
    >
      {({ data, unavailable }) => (
        <>
          {data.length === 0 && unavailable.length === 0 && <Nothing>Nothing waits for you.</Nothing>}
          <Rows>
            {data.map((e) => {
              const from = waitingFrom(e);
              const { one, icon } = WAITING_KINDS[e.kind];
              return <Row key={waitingId(e)} icon={icon} name={waitingName(e)} line={`${one} · ${sayWhyItWaits(e, names[from.toLowerCase()] ?? (from || "Someone"))}`} at={e.since} to={waitingPath(e)} onNavigate={onNavigate} />;
            })}
          </Rows>
          {unavailable.length > 0 && <Nothing>{sayMissing(unavailable)} did not load. Your Inbox may show more.</Nothing>}
        </>
      )}
    </Part>
  );
}

function Empty({ guest, onNavigate }: { guest: boolean; onNavigate: Go }) {
  if (guest) return <div className="mt-3 rounded-lg border bg-card px-5"><Say icon={House} title="Nothing is shared with you just now">When someone shares something, it appears here. You also get an email if you have that on.</Say></div>;
  return (
    <div className="mt-3 rounded-lg border bg-card px-5">
      <Say
        icon={House}
        title="This page fills as you work"
        actions={
          <>
            <Button type="button" onClick={() => onNavigate("/assets")}>Look at Assets</Button>
            <Button type="button" variant="outline" onClick={() => onNavigate("/projects")}>Look at Projects</Button>
          </>
        }
      >
        Requests that need your answer are listed first. Items you opened and starred are below.
      </Say>
    </div>
  );
}
