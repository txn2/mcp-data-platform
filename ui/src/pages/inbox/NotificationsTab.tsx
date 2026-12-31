import { AtSign, BadgeCheck, BookOpen, CircleUser, FileText, Gauge, Hash, Mail, MailOpen, MessageSquare, Bell, Plug, SearchX, Share2, ShieldCheck, TriangleAlert, Zap, type LucideIcon } from "lucide-react";

import { useNames } from "@/api/portal/hooks/names";
import { NOTICES_AT_ONCE, useMarkNotice, useNotices, useReadAll, useUnreadNotificationCount, type NotificationItem } from "@/api/portal/hooks/notifications";
import { MessageText } from "@/components/ui/discussion";
import { Button, IconButton } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { Say } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { withoutMarks } from "@/lib/discussion";
import { inApp, inBase } from "@/lib/inApp";
import { EMPTY_LIST, isNarrowed, type ListState } from "@/lib/list";
import { categoryLabel, NOTIFICATION_CATEGORIES } from "@/lib/notificationCategories";
import { plural, sayCount } from "@/lib/values";
import { Chips } from "./Chips";
import type { TabProps } from "./listing";
import { StreamBody, StreamRow, StreamRows, StreamSearch } from "./Stream";

const ICONS: Record<string, LucideIcon> = {
  share: Share2, comment: MessageSquare, mention: AtSign, approval: BadgeCheck, alert: TriangleAlert, script_run: Zap, budget: Gauge, connection_auth: Plug,
  review_queue: BookOpen, verification: ShieldCheck, channel: Hash, message: FileText, account: CircleUser,
};
const SETTINGS = "/settings";
const EVERY = "every";

/** Everything the reader was told, also what no email was sent about (#3309). */
export function NotificationsTab({ state, onState, onConversation, onNavigate }: TabProps & { onNavigate: (path: string) => void }) {
  const list = useNotices(state);
  const { first } = list;
  if (first && list.all === 0) return <Say icon={Bell} title="No notifications">Shares, replies, mentions and alerts appear here, even if you turned off email for them.</Say>;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5" aria-busy={list.searching || undefined}>
      <StreamSearch label="Search notifications" value={state.q} onChange={(q) => onState({ ...state, q, page: 1 })} />
      <Narrow state={state} list={first} onState={onState} />
      <StreamBody what="Your notifications" read={list.read} shown={list.rows.length} total={list.total} step={NOTICES_AT_ONCE} empty={<NoneOfThese state={state} onAll={() => onState({ ...EMPTY_LIST })} />}>
        <Groups rows={list.rows} find={state.q} onConversation={onConversation} onNavigate={onNavigate} />
      </StreamBody>
      {first && (
        <p className="text-xs text-muted-foreground">
          {first.retention_days > 0 && `Kept for ${plural(first.retention_days, "day")}. `}
          <a href={inBase(SETTINGS)} onClick={openHere(() => onNavigate(SETTINGS))} className="inline-flex items-center text-link underline underline-offset-2 max-md:min-h-11">Email settings</a>
        </p>
      )}
    </div>
  );
}

type Listed = { all: number; filters?: Record<string, { value: string; count: number }[]> } | undefined;

const chosen = (state: ListState, filter: string) => state.filters[filter]?.[0] ?? "";

/** What of it is shown, and marking all of it as read. */
function Narrow({ state, list, onState }: { state: ListState; list: Listed; onState: TabProps["onState"] }) {
  const unread = useUnreadNotificationCount().data?.unread;
  const kind = chosen(state, "category");
  const set = (filter: string, value: string) => onState({ ...state, page: 1, filters: { ...state.filters, [filter]: value ? [value] : [] } });
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <Chips label="Show" value={chosen(state, "unread")} onChange={(v) => set("unread", v)} chips={[{ value: "", label: "All", count: list?.all }, { value: "yes", label: "Unread", count: unread }]} />
      <Kinds value={kind} list={list} onChange={(v) => set("category", v)} />
      {/* Not while the list is narrowed: it would mark what is not on the screen. */}
      {Boolean(unread) && state.q.trim() === "" && kind === "" && <ReadAll unread={unread ?? 0} />}
    </div>
  );
}

function Kinds({ value, list, onChange }: { value: string; list: Listed; onChange: (value: string) => void }) {
  const held = list?.filters?.["category"] ?? [];
  const offered = NOTIFICATION_CATEGORIES.filter((c) => c.value === value || held.some((h) => h.value === c.value));
  const count = (kind: string) => held.find((h) => h.value === kind)?.count;
  return (
    <Select value={value || EVERY} onValueChange={(v) => onChange(v === EVERY ? "" : v)}>
      <SelectTrigger aria-label="Type" className="w-auto min-w-40"><SelectValue /></SelectTrigger>
      <SelectContent>
        <SelectItem value={EVERY}>All types</SelectItem>
        {offered.map((c) => <SelectItem key={c.value} value={c.value}>{c.label}{count(c.value) !== undefined && ` (${sayCount(count(c.value)!)})`}</SelectItem>)}
      </SelectContent>
    </Select>
  );
}

function ReadAll({ unread }: { unread: number }) {
  const all = useReadAll();
  return (
    <>
      <Button type="button" variant="ghost" busy={all.isPending && "Saving…"} onClick={() => all.mutate()}>Mark all {sayCount(unread)} as read</Button>
      {all.isError && <span role="alert" className="text-destructive">The notifications could not be marked as read. Try again.</span>}
    </>
  );
}

function NoneOfThese({ state, onAll }: { state: ListState; onAll: () => void }) {
  const kind = chosen(state, "category");
  const show = <Button type="button" variant="outline" onClick={onAll}>Show all</Button>;
  const words = state.q.trim();
  if (words) return <Say icon={SearchX} title={`No notifications match “${words}”.`} actions={show} />;
  if (kind) return <Say icon={SearchX} title={`No notifications of the type “${categoryLabel(kind)}”.`} actions={show} />;
  return <Say icon={MailOpen} title="No unread notifications." actions={isNarrowed(state) && show} />;
}

const DAY = 86_400_000;

/** Under which heading a notification stands. */
export function groupOf(at: string, now = new Date()): string {
  const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const then = new Date(at).getTime();
  if (then >= midnight) return "Today";
  if (then >= midnight - DAY) return "Yesterday";
  return then >= midnight - 6 * DAY ? "Last 7 days" : "Earlier";
}

type Opens = Pick<TabProps, "onConversation"> & { onNavigate: (path: string) => void };

function Groups({ rows, find, ...opens }: { rows: NotificationItem[]; find: string } & Opens) {
  const names = useNames(rows.map((n) => n.actor));
  const groups = new Map<string, NotificationItem[]>();
  for (const n of rows) {
    const group = groupOf(n.received_at);
    groups.set(group, [...(groups.get(group) ?? []), n]);
  }
  return (
    <>
      {[...groups].map(([name, held]) => (
        <section key={name} aria-label={name} className="grid grid-cols-[minmax(0,1fr)] gap-1">
          <h2 className="text-xs font-semibold text-soft-foreground">{name}</h2>
          <StreamRows label={name}>{held.map((n) => <Notice key={n.id} n={n} name={names[n.actor?.toLowerCase() ?? ""]} find={find} {...opens} />)}</StreamRows>
        </section>
      ))}
    </>
  );
}

interface Way {
  href?: string;
  /** The host of another site, which opens in a new tab. */
  host?: string;
  path?: string;
}

/** Where a notification leads. Only a page of the portal or a web address. */
export function wayOf(link: string | undefined): Way {
  const path = inApp(link);
  if (path) return { path, href: inBase(path) };
  if (!link || !URL.canParse(link, window.location.origin)) return {};
  const url = new URL(link, window.location.origin);
  return /^https?:$/.test(url.protocol) ? { href: url.href, host: url.host } : {};
}

/** Where what was shared is in the portal. The link of a share is its shared page, which a person without an account can open too. */
const SHARED: Record<string, string> = { asset: "/assets/", collection: "/collections/" };

/** Where a notification leads its reader, who is signed in. */
export function wayTo(n: Pick<NotificationItem, "category" | "kind" | "item_id" | "link">): Way {
  const own = n.category === "share" && n.item_id ? SHARED[n.kind] : undefined;
  return wayOf(own ? own + encodeURIComponent(n.item_id!) : n.link);
}

function factsOf(n: NotificationItem, { href, host }: Way): string {
  return [
    categoryLabel(n.category),
    n.automation && `from the automation ${n.automation}`,
    n.channel && `sent to ${n.channel}`,
    n.persona && `sent to everyone with the persona ${n.persona}`,
    host && `opens ${host} in a new tab`,
    !href && !n.thread_id && "no link",
  ].filter(Boolean).join(" · ");
}

function Notice({ n, name, find, onConversation, onNavigate }: { n: NotificationItem; name?: string; find: string } & Opens) {
  const mark = useMarkNotice();
  const way = wayTo(n);
  // The server names people by address.
  const title = n.actor && name ? n.subject.replace(n.actor, name) : n.subject;
  const open = () => {
    if (n.unread) mark.mutate({ id: n.id, unread: false });
    if (n.thread_id) onConversation(n.thread_id);
    else if (way.path) onNavigate(way.path);
  };
  const Turn = n.unread ? MailOpen : Mail;
  return (
    <StreamRow
      icon={ICONS[n.category] ?? Bell}
      fresh={n.unread}
      freshWord="Unread"
      title={<MessageText text={title} find={find} />}
      at={n.received_at}
      text={n.excerpt && <MessageText text={n.thread_id ? withoutMarks(n.excerpt) : n.excerpt} find={find} />}
      facts={mark.isError ? <span role="alert" className="text-destructive">The notification could not be updated. Try again.</span> : <span>{factsOf(n, way)}</span>}
      href={way.href}
      away={Boolean(way.host)}
      onOpen={open}
      aside={<IconButton label={n.unread ? "Mark as read" : "Mark as unread"} disabled={mark.isPending} onClick={() => mark.mutate({ id: n.id, unread: !n.unread })}><Turn aria-hidden /></IconButton>}
    />
  );
}
