import { useCallback, useEffect, useState } from "react";
import { Bell, Clock, Inbox, Megaphone, Plus, type LucideIcon } from "lucide-react";
import { useUnreadNotificationCount, useWaiting } from "@/api/portal/hooks";
import { ActivityFeed } from "@/components/feedback/ActivityFeed";
import { FeedbackPanel } from "@/components/feedback/FeedbackPanel";
import { NotificationsPanel } from "@/components/feedback/NotificationsPanel";
import { ThreadSlideOver } from "@/components/feedback/ThreadSlideOver";
import { SlideOver } from "@/components/feedback/SlideOver";
import { NewThreadForm } from "@/components/feedback/NewThreadForm";
import { GeneralFeedbackNotice } from "@/components/feedback/GeneralFeedbackNotice";
import { WaitingPanel } from "@/components/inbox/WaitingPanel";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { threadInHash } from "@/components/feedback/threadHash";

interface Props {
  onNavigate: (path: string) => void;
}

type Tab = "waiting" | "recent" | "general" | "notifications";

const TAB_ITEMS: { key: Tab; label: string; icon: LucideIcon; feedback?: boolean }[] = [
  { key: "waiting", label: "Waiting on you", icon: Inbox },
  { key: "recent", label: "Recent", icon: Clock, feedback: true },
  { key: "general", label: "General", icon: Megaphone, feedback: true },
  { key: "notifications", label: "Notifications", icon: Bell },
];

// FeedbackPage is the portal's Inbox (#617, renamed by #1798, rebuilt by
// #2907), every signed-in person's whatever their areas:
//   - Waiting on you: everything that needs the reader, from every source,
//     acted on in place. It opens here.
//   - Recent: every thread on items the reader can open, newest first.
//   - General: the shared standalone suggestion channel.
//   - Notifications: everything the reader was told, emailed or not.
// Recent and General are threads, read through the Feedback area; a persona
// without it has Waiting on you (requests only) and Notifications.
//
// The address names the tab (#waiting, #recent, #general, #notifications), so
// an email links to one, and a thread (#thread-<id>) opens in a slide-over
// with a link back to its item.
//
// The page returns flowing content: `main` (AppShell) is the only scroll
// container, as it is on every other page.

const TABS: readonly Tab[] = ["waiting", "recent", "general", "notifications"];

/** tabInHash is the tab the address names, or null. */
function tabInHash(): Tab | null {
  const name = window.location.hash.slice(1);
  return (TABS as readonly string[]).includes(name) ? (name as Tab) : null;
}

/** setHash names the tab or thread in the address without a history entry. */
function setHash(hash: string) {
  window.history.replaceState(window.history.state, "", `${window.location.pathname}${window.location.search}${hash}`);
}

export function FeedbackPage({ onNavigate }: Props) {
  const feedbackArea = usePortalAccess().feedback;
  const allowed = (t: Tab) => feedbackArea || !TAB_ITEMS.find((i) => i.key === t)?.feedback;
  const [tab, setTab] = useState<Tab>(() => {
    const named = tabInHash();
    return named && allowed(named) ? named : "waiting";
  });
  const [openThreadId, setOpenThreadIdState] = useState<string | null>(() => (feedbackArea ? threadInHash() : null));
  const [composing, setComposing] = useState(false);

  const setOpenThreadId = useCallback((id: string | null) => {
    if (id === null && threadInHash()) setHash(`#${tab}`);
    if (id !== null) setHash(`#thread-${id}`);
    setOpenThreadIdState(id);
  }, [tab]);

  // A link to another tab or thread followed while the page is open opens it.
  useEffect(() => {
    const onHash = () => {
      const id = threadInHash();
      if (id && feedbackArea) {
        setOpenThreadIdState(id);
        return;
      }
      const named = tabInHash();
      if (named && (feedbackArea || !TAB_ITEMS.find((i) => i.key === named)?.feedback)) setTab(named);
    };
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, [feedbackArea]);

  // Switching tabs closes any open slide-over so it never lingers over a
  // different tab's content.
  const selectTab = (next: Tab) => {
    setTab(next);
    setHash(`#${next}`);
    setOpenThreadIdState(null);
    setComposing(false);
  };

  const waitingCount = useWaiting().data?.total ?? 0;
  const unreadCount = useUnreadNotificationCount().data?.unread ?? 0;
  const counts: Partial<Record<Tab, { n: number; label: string }>> = {
    waiting: { n: waitingCount, label: `${waitingCount} waiting` },
    notifications: { n: unreadCount, label: `${unreadCount} unread` },
  };

  return (
    <div className="space-y-4">
      {/* The section is named by the header bar and by its intro, so this row
          carries the action alone rather than a third copy of the title. */}
      {feedbackArea && (
        <div className="flex justify-end">
          <Button
            type="button"
            onClick={() => {
              setOpenThreadId(null);
              setComposing(true);
            }}
          >
            <Plus /> New feedback
          </Button>
        </div>
      )}

      <Tabs value={tab} onValueChange={(v) => selectTab(v as Tab)} className="gap-4">
        <TabsList
          variant="line"
          className="group-data-[orientation=horizontal]/tabs:h-auto w-full justify-start gap-1 overflow-x-auto border-b p-0"
        >
          {TAB_ITEMS.filter((t) => allowed(t.key)).map((t) => {
            const count = counts[t.key];
            return (
              <TabsTrigger
                key={t.key}
                value={t.key}
                className="flex-none px-3 py-2 group-data-[orientation=horizontal]/tabs:after:bottom-[-1px]"
              >
                <t.icon /> {t.label}
                {count && count.n > 0 ? (
                  <Badge variant="info" className="px-1.5 text-[11px]" aria-label={count.label}>
                    {count.n}
                  </Badge>
                ) : null}
              </TabsTrigger>
            );
          })}
        </TabsList>

        {/* No `overflow` on any panel: the page is as tall as its content and
            scrolls with `main`. */}
        <TabsContent value="waiting" className="rounded-lg border bg-card">
          <WaitingPanel onOpenThread={setOpenThreadId} onNavigate={onNavigate} />
        </TabsContent>
        {feedbackArea && (
          <>
            <TabsContent value="recent" className="rounded-lg border bg-card">
              <ActivityFeed onOpenThread={setOpenThreadId} onNavigate={onNavigate} />
            </TabsContent>
            <TabsContent value="general" className="rounded-lg border bg-card">
              <FeedbackPanel target={{ type: "standalone" }} canModerate={false} flow />
            </TabsContent>
          </>
        )}
        <TabsContent value="notifications">
          <NotificationsPanel onNavigate={onNavigate} onOpenThread={feedbackArea ? setOpenThreadId : undefined} />
        </TabsContent>
      </Tabs>

      {openThreadId && (
        <ThreadSlideOver
          threadId={openThreadId}
          onClose={() => setOpenThreadId(null)}
          onNavigate={onNavigate}
        />
      )}

      {composing && (
        <SlideOver onClose={() => setComposing(false)}>
          <div className="border-b px-4 py-2">
            <GeneralFeedbackNotice />
          </div>
          <div className="min-h-0 flex-1 overflow-auto">
            <NewThreadForm
              target={{ type: "standalone" }}
              availableAnchor={null}
              onCancel={() => setComposing(false)}
              onCreated={(threadId) => {
                setComposing(false);
                setTab("general");
                setOpenThreadId(threadId);
              }}
            />
          </div>
        </SlideOver>
      )}
    </div>
  );
}
