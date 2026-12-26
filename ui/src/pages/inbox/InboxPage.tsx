import { useMemo, useState } from "react";
import { Plus } from "lucide-react";

import { useUnreadNotificationCount, useWaiting } from "@/api/portal/hooks";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { sayCount } from "@/lib/values";
import { ConversationPanel } from "./ConversationPanel";
import { GeneralTab } from "./GeneralTab";
import type { TabProps } from "./listing";
import { NewPost } from "./NewPost";
import { NotificationsTab } from "./NotificationsTab";
import { RecentTab } from "./RecentTab";
import { useInboxAddress, type InboxTab, type Navigate } from "./address";
import { WaitingTab } from "./waiting/WaitingTab";

const TABS: { id: InboxTab; label: React.ReactNode; feedback?: boolean }[] = [
  { id: "waiting", label: <span>Waiting<span className="max-md:sr-only"> for you</span></span> },
  { id: "recent", label: "Recent", feedback: true },
  { id: "general", label: "General", feedback: true },
  { id: "notifications", label: "Notifications" },
];

/**
 * The Inbox (#3306 to #3309): what needs the reader, what is being said, and
 * what they were told. The address names the tab, what is searched for in it,
 * and the conversation that is open.
 */
export function InboxPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  // Recent and General are read through the Feedback area.
  const talks = usePortalAccess().feedback;
  const at = useInboxAddress(currentPath, onNavigate, talks);
  const [writing, setWriting] = useState(false);
  const counts: Partial<Record<InboxTab, number>> = { waiting: useWaiting().data?.total, notifications: useUnreadNotificationCount().data?.unread };
  const list: TabProps = { state: at.state, onState: at.onState, hrefOf: at.hrefOf, onConversation: at.onConversation };
  const posted = (id: string) => {
    setWriting(false);
    at.onConversation(id);
  };
  const shown = useMemo(() => TABS.filter((t) => talks || !t.feedback), [talks]);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <PageHeader title="Inbox" actions={at.tab === "general" && <Button type="button" onClick={() => setWriting(true)}><Plus />New post</Button>} />
      <Tabs value={at.tab} onValueChange={(t) => at.onTab(t as InboxTab)} className="gap-3">
        <TabsList aria-label="Parts of the Inbox">
          {shown.map((t) => <TabsTrigger key={t.id} value={t.id}>{t.label}<Count n={counts[t.id]} /></TabsTrigger>)}
        </TabsList>
        <TabsContent value="waiting"><WaitingTab open={at.open} onConversation={at.onConversation} onNavigate={onNavigate} /></TabsContent>
        <TabsContent value="recent"><RecentTab {...list} /></TabsContent>
        <TabsContent value="general"><GeneralTab {...list} onWrite={() => setWriting(true)} /></TabsContent>
        <TabsContent value="notifications"><NotificationsTab {...list} onNavigate={onNavigate} /></TabsContent>
      </Tabs>
      {at.conversation && <ConversationPanel key={at.conversation} id={at.conversation} onClose={at.onClose} onNavigate={onNavigate} />}
      {writing && <NewPost onClose={() => setWriting(false)} onPosted={posted} hrefOf={at.hrefOf} />}
    </div>
  );
}

const Count = ({ n }: { n?: number }) => (n ? <Badge variant="muted" className="font-semibold text-foreground">{n > 99 ? "99+" : sayCount(n)}</Badge> : null);
