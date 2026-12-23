import { useQuery } from "@tanstack/react-query";
import { LoadFailed } from "@/components/patterns/LoadFailed";
import { apiFetch } from "@/api/portal/client";
import { useFavorites, useRecents, type LibraryItem } from "@/api/portal/hooks/library";
import { libraryItemPath } from "@/lib/libraryPath";
import { useWaiting, type WaitingEntry } from "@/api/portal/hooks/waiting";
import type { Asset, PaginatedResponse } from "@/api/portal/types";
import { formatRelative } from "@/components/feedback/meta";
import { KIND_LABEL, formatSince, portalPath } from "@/components/inbox/waitingText";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { useAuthStore } from "@/stores/auth";
import { itemDetail } from "./homeFormat";
import { SharedSitesSection } from "./SharedSitesSection";

interface Props {
  onNavigate: (path: string) => void;
}

/** The path that opens a library entry. */
export function itemPath(item: { kind: string; id: string }): string {
  return libraryItemPath(item);
}

/**
 * HomePage is the portal's landing page (#2504): what the reader opened, what
 * they starred, their drafts, and what is waiting on them. Assets keeps its
 * own page at /assets. Every list is read under the reader's own access, so an
 * item they can no longer open is simply absent.
 */
export function HomePage({ onNavigate }: Props) {
  const recents = useRecents(8);
  const favorites = useFavorites(8);
  const me = useAuthStore((s) => s.user?.email ?? "");

  // The same list and count as the Inbox's tab and the rail badge (#2907).
  const waiting = useWaiting();
  const shown = (waiting.data?.data ?? []).slice(0, HOME_WAITING);
  const more = (waiting.data?.total ?? 0) - shown.length;

  return (
    <div className="space-y-5">
      <div className="space-y-1">
        <h1 className="text-2xl font-semibold">Home</h1>
        <p className="text-sm text-muted-foreground">
          What you opened, what you starred, the sites shared with you, and what is waiting on you.
        </p>
      </div>
      <SharedSitesSection />
      <div className="grid gap-4 md:grid-cols-2">
        <HomeSection
          title="Recent"
          note="Newest first"
          empty="Nothing opened yet. Assets and collections you open appear here."
          loading={recents.isLoading}
          onRetry={retryOf(recents)}
          items={(recents.data ?? []).map((it) => ({
            key: `${it.kind}:${it.id}`,
            label: it.name,
            detail: itemDetail(it, me),
            meta: `Opened ${formatRelative(it.at)}`,
            path: itemPath(it),
          }))}
          onNavigate={onNavigate}
        />
        <HomeSection
          title="Favorites"
          empty="Star an asset, collection or view to keep it here and in the sidebar."
          loading={favorites.isLoading}
          onRetry={retryOf(favorites)}
          items={(favorites.data ?? []).map((it: LibraryItem) => ({
            key: `${it.kind}:${it.id}`,
            label: it.name,
            detail: itemDetail(it, me),
            meta: it.kind === "collection" ? "Collection" : it.kind === "view" ? "View" : "Asset",
            path: itemPath(it),
          }))}
          onNavigate={onNavigate}
        />
        <DraftsSection onNavigate={onNavigate} />
        <HomeSection
          title="Waiting on you"
          count={waiting.data?.total}
          link={{ label: "Inbox", path: "/feedback#waiting" }}
          empty="Nothing is waiting on you."
          loading={waiting.isLoading}
          onRetry={retryOf(waiting)}
          items={shown.map((e: WaitingEntry) => ({
            key: `${e.kind}:${e.id}`,
            label: e.title,
            detail: KIND_LABEL[e.kind],
            meta: formatSince(e.since),
            path: waitingPath(e),
          }))}
          more={more > 0 ? { label: `${more} more in your Inbox`, path: "/feedback#waiting" } : undefined}
          onNavigate={onNavigate}
        />
      </div>
    </div>
  );
}

/**
 * DraftsSection is the reader's Draft assets. A reader whose assets level is
 * shared owns none, so it could only ever be empty for them, an external
 * person above all, and is left out (#2724).
 */
function DraftsSection({ onNavigate }: Props) {
  const ownsAssets = usePortalAccess().assets !== "shared";
  const drafts = useQuery({
    queryKey: ["home", "drafts"],
    queryFn: () => apiFetch<PaginatedResponse<Asset>>("/assets?scope=mine&status=draft&limit=5"),
    enabled: ownsAssets,
  });
  if (!ownsAssets) return null;
  return (
    <HomeSection
      title="My drafts"
      link={{ label: "All drafts in Assets", path: "/assets" }}
      empty="No drafts. Set an asset's status to Draft to list it here."
      loading={drafts.isLoading}
      onRetry={retryOf(drafts)}
      items={(drafts.data?.data ?? []).map((a) => ({ key: a.id, label: a.name, badge: "Draft", path: `/assets/${a.id}` }))}
      onNavigate={onNavigate}
    />
  );
}

/** HOME_WAITING is how many waiting entries Home lists before "more in your Inbox". */
const HOME_WAITING = 5;

/**
 * waitingPath is where an entry opens (#2907): where it lives, so a thread on
 * a knowledge page or in General opens that thread in the Inbox.
 */
export function waitingPath(e: WaitingEntry): string {
  return portalPath(e.link);
}

interface Row {
  key: string;
  label: string;
  /** A second line under the label: whose it is and when it changed (#2734). */
  detail?: string;
  meta?: string;
  badge?: string;
  path: string;
}

/** retryOf is the retry of a list that did not load, or undefined for one that did. */
function retryOf(q: { isError: boolean; data?: unknown; refetch: () => unknown }): (() => void) | undefined {
  return q.isError && q.data === undefined ? () => void q.refetch() : undefined;
}

function HomeSection({
  title,
  note,
  link,
  empty,
  loading,
  onRetry,
  items,
  more,
  count,
  onNavigate,
}: {
  title: string;
  /** How many there are in all, beside the title. */
  count?: number;
  note?: string;
  link?: { label: string; path: string };
  empty: string;
  loading: boolean;
  /** Set when the list did not load, so whether it is empty is not known (#3545). */
  onRetry?: () => void;
  items: Row[];
  /** A last line linking to the rest, when the list shows only some. */
  more?: { label: string; path: string };
  onNavigate: (path: string) => void;
}) {
  return (
    <section aria-label={title} className="flex flex-col gap-2 rounded-xl border bg-card p-4">
      <div className="flex items-baseline justify-between gap-2">
        <h2 className="text-base font-semibold">
          {title}
          {count ? <span className="ml-2 rounded-full bg-muted px-2 py-0.5 text-xs font-normal text-muted-foreground">{count}</span> : null}
        </h2>
        {note && <span className="text-xs text-muted-foreground">{note}</span>}
        {link && (
          <button type="button" className="text-sm text-primary hover:underline" onClick={() => onNavigate(link.path)}>
            {link.label}
          </button>
        )}
      </div>
      {onRetry && <LoadFailed className="py-4" title={`${title} could not be loaded`} onRetry={onRetry} />}
      {!onRetry && !loading && items.length === 0 && (
        <p className="rounded-lg border border-dashed px-3 py-4 text-sm text-muted-foreground">{empty}</p>
      )}
      <ul className="flex flex-col">
        {items.map((r) => (
          <li key={r.key} className="border-b last:border-b-0">
            <button
              type="button"
              onClick={() => onNavigate(r.path)}
              className="flex min-h-11 w-full items-center justify-between gap-3 py-2 text-left text-sm hover:text-primary"
            >
              <span className="flex min-w-0 flex-col gap-0.5">
                <span className="truncate">{r.label}</span>
                {r.detail && <span className="truncate text-xs text-muted-foreground">{r.detail}</span>}
              </span>
              {r.badge ? (
                <span className="shrink-0 rounded-full bg-muted px-2 py-0.5 text-xs text-muted-foreground">{r.badge}</span>
              ) : (
                <span className="max-w-[50%] shrink-0 truncate text-xs text-muted-foreground">{r.meta}</span>
              )}
            </button>
          </li>
        ))}
      </ul>
      {more && (
        <button type="button" className="self-start text-sm text-primary hover:underline" onClick={() => onNavigate(more.path)}>
          {more.label}
        </button>
      )}
    </section>
  );
}
