import { useMemo, useState, type ReactNode } from "react";
import { RefreshCw } from "lucide-react";
import { NOTIFICATION_CATEGORIES, categoryLabel } from "@/lib/notificationCategories";
import {
  useMarkNotificationsRead,
  useMyNotifications,
  useUnreadNotificationCount,
  type NotificationItem,
} from "@/api/portal/hooks";
import { FilterChip } from "@/components/FilterChip";
import { Badge } from "@/components/ui/badge";
import { Button, buttonVariants } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { formatSince, portalPath, threadOfLink } from "@/components/inbox/waitingText";

const PER_PAGE = 20;
/** A choice needs a value of its own: none is taken for nothing chosen. */
const ALL_KINDS = "all";

/**
 * NotificationsPanel is the Inbox's Notifications tab (#2512, #2906):
 * everything the signed-in person was told, emailed or not, newest first,
 * each with what it said. Opening one marks it read and goes where it links.
 *
 * It carries no delivery state: whether an email went out is the
 * administrators' delivery history. The endpoint is self-scoped server-side,
 * so there is nothing here to choose whose notifications to read.
 */
export function NotificationsPanel({
  onNavigate,
  onOpenThread,
}: {
  onNavigate: (path: string) => void;
  /** Opens a thread beside the list; absent for a persona without Feedback. */
  onOpenThread?: (id: string) => void;
}) {
  const [page, setPage] = useState(1);
  const [unreadOnly, setUnreadOnly] = useState(false);
  const [category, setCategory] = useState("");
  const query = useMemo(
    () => ({ page, per_page: PER_PAGE, unread: unreadOnly, category }),
    [page, unreadOnly, category],
  );
  const { data, isLoading, error, refetch } = useMyNotifications(query);
  const markRead = useMarkNotificationsRead();

  const open = (item: NotificationItem) => {
    if (item.unread) markRead.mutate([item.id]);
    if (item.link) follow(item.link, onNavigate, onOpenThread);
  };

  return (
    <div className="rounded-lg border bg-card">
      <Filters
        unreadOnly={unreadOnly}
        category={category}
        onUnread={(only) => {
          setUnreadOnly(only);
          setPage(1);
        }}
        onCategory={(c) => {
          setCategory(c);
          setPage(1);
        }}
      />

      <Body
        items={data?.data}
        isLoading={isLoading}
        error={error}
        onRetry={() => void refetch()}
        empty={<Empty unreadOnly={unreadOnly} filtered={category !== ""} onShowAll={() => setUnreadOnly(false)} />}
        onOpen={open}
      />
      <Pager page={page} total={data?.total ?? 0} retentionDays={data?.retention_days} onPage={setPage} />
    </div>
  );
}

/** follow goes where a notification links: a thread beside the list, a portal page, or another site in a new tab. */
function follow(link: string, onNavigate: (path: string) => void, onOpenThread?: (id: string) => void) {
  const url = new URL(link, window.location.origin);
  if (url.origin !== window.location.origin) {
    window.open(link, "_blank", "noopener");
    return;
  }
  const thread = threadOfLink(url.pathname + url.hash);
  if (thread && onOpenThread) onOpenThread(thread);
  else onNavigate(portalPath(url.pathname + url.search + url.hash));
}

function Body({
  items,
  isLoading,
  error,
  onRetry,
  empty,
  onOpen,
}: {
  items: NotificationItem[] | undefined;
  isLoading: boolean;
  error: unknown;
  onRetry: () => void;
  empty: ReactNode;
  onOpen: (item: NotificationItem) => void;
}) {
  if (error) {
    return (
      <div className="flex flex-wrap items-center gap-3 p-5">
        <p className="text-sm">Notifications could not be loaded.</p>
        <Button size="sm" variant="outline" onClick={onRetry}>
          <RefreshCw /> Try again
        </Button>
      </div>
    );
  }
  if (isLoading) return <p className="p-5 text-sm text-muted-foreground">Loading...</p>;
  if (!items || items.length === 0) return <>{empty}</>;
  return (
    <ul className="divide-y" aria-label="Notifications">
      {items.map((item) => (
        <NotificationRow key={item.id} item={item} onOpen={() => onOpen(item)} />
      ))}
    </ul>
  );
}

/** Pager says which of how many are shown, how long they are kept, and pages when there is more than one page. */
function Pager({
  page,
  total,
  retentionDays,
  onPage,
}: {
  page: number;
  total: number;
  retentionDays?: number;
  onPage: (update: (p: number) => number) => void;
}) {
  if (total === 0) return null;
  const totalPages = Math.ceil(total / PER_PAGE);
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 border-t px-5 py-3">
      <span className="text-xs text-muted-foreground">
        Showing {(page - 1) * PER_PAGE + 1}-{Math.min(page * PER_PAGE, total)} of {total}.
        {retentionDays ? ` Notifications are kept for ${retentionDays} days.` : ""}
      </span>
      {totalPages > 1 && (
        <div className="flex gap-2">
          <Button type="button" variant="outline" size="sm" onClick={() => onPage((p) => Math.max(1, p - 1))} disabled={page <= 1}>
            Previous
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => onPage((p) => Math.min(totalPages, p + 1))}
            disabled={page >= totalPages}
          >
            Next
          </Button>
        </div>
      )}
    </div>
  );
}

// Filters chooses every notification or the unread ones (#2512), one kind or
// all, and marks every one read.
function Filters({
  unreadOnly,
  category,
  onUnread,
  onCategory,
}: {
  unreadOnly: boolean;
  category: string;
  onUnread: (unreadOnly: boolean) => void;
  onCategory: (category: string) => void;
}) {
  const unread = useUnreadNotificationCount().data?.unread ?? 0;
  const markRead = useMarkNotificationsRead();
  return (
    <div className="flex flex-wrap items-center gap-1.5 border-b px-5 py-3">
      <FilterChip label="All" active={!unreadOnly} onClick={() => onUnread(false)} />
      <FilterChip label="Unread" count={unread} active={unreadOnly} onClick={() => onUnread(true)} />
      <Select value={category || ALL_KINDS} onValueChange={(c) => onCategory(c === ALL_KINDS ? "" : c)}>
        <SelectTrigger aria-label="Kind" className="w-auto md:ml-2"><SelectValue /></SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL_KINDS}>All kinds</SelectItem>
          {NOTIFICATION_CATEGORIES.map((c) => <SelectItem key={c.value} value={c.value}>{c.plural}</SelectItem>)}
        </SelectContent>
      </Select>
      {unread > 0 && (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="ml-auto"
          disabled={markRead.isPending}
          onClick={() => markRead.mutate([])}
        >
          Mark all read
        </Button>
      )}
    </div>
  );
}

// Empty says why the list is empty rather than leaving a blank panel.
function Empty({ unreadOnly, filtered, onShowAll }: { unreadOnly: boolean; filtered: boolean; onShowAll: () => void }) {
  if (unreadOnly) {
    return (
      <div className="flex flex-wrap items-center gap-3 p-5">
        <p className="text-sm text-muted-foreground">You have read everything.</p>
        <Button size="sm" variant="outline" onClick={onShowAll}>
          Show all
        </Button>
      </div>
    );
  }
  if (filtered) return <p className="p-5 text-sm text-muted-foreground">Nothing of this kind.</p>;
  return (
    <p className="p-5 text-sm text-muted-foreground">
      No notifications yet. When someone shares something with you, replies to your feedback or names you, it appears
      here, whether or not you get email.
    </p>
  );
}

function NotificationRow({ item, onOpen }: { item: NotificationItem; onOpen: () => void }) {
  const detail = [item.excerpt, item.persona ? `You are in ${item.persona}.` : ""].filter(Boolean).join(" ");
  return (
    <li>
      <Button
        type="button"
        variant="ghost"
        onClick={onOpen}
        className="h-auto w-full items-start justify-between gap-3 rounded-none border-0 px-5 py-3 text-left font-normal whitespace-normal focus-visible:-outline-offset-2"
        data-testid={`notification-${item.id}`}
      >
        <span className="min-w-0 space-y-0.5">
          <span className={`block text-sm ${item.unread ? "font-semibold" : ""}`}>
            {item.unread && <span className="mr-1.5 inline-block size-2 rounded-full bg-primary" aria-label="Unread" />}
            {item.subject}
          </span>
          {item.automation && (
            <span className="block text-xs text-muted-foreground">from the automation {item.automation}</span>
          )}
          {detail && <span className="line-clamp-2 block text-sm text-muted-foreground">{detail}</span>}
        </span>
        <span className="flex shrink-0 flex-col items-end gap-1 text-xs text-muted-foreground">
          <Badge variant="muted">{categoryLabel(item.category)}</Badge>
          <span>{formatSince(item.received_at)}</span>
          {item.category === "message" && item.item_id && (
            <span className={buttonVariants({ variant: "outline", size: "xs" })}>Open report</span>
          )}
        </span>
      </Button>
    </li>
  );
}
