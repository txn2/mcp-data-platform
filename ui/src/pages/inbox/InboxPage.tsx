import { useMemo, useState } from "react";

import { useUnreadNotificationCount, useWaiting } from "@/api/portal/hooks";
import { useMyWorkCount } from "@/api/portal/hooks/work";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Badge } from "@/components/ui/badge";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { sayCount } from "@/lib/values";
import { MyWork } from "@/pages/projects/work/mine/MyWork";
import { ConversationPanel } from "./ConversationPanel";
import { GeneralTab } from "./GeneralTab";
import type { TabProps } from "./listing";
import { NewPost } from "./NewPost";
import { NotificationsTab } from "./NotificationsTab";
import { RecentTab } from "./RecentTab";
import { hasTab, INBOX_TABS, useInboxAddress, type InboxTab, type Navigate } from "./address";
import { WaitingTab } from "./waiting/WaitingTab";

/**
 * The Inbox (#3306 to #3309): what needs the reader, the work assigned to them
 * (#3639), what is being said, and what they were told. The address names the tab, what is searched for in it,
 * and the conversation that is open. What only one tab can do stands in that
 * tab, so that the tabs do not move when another is opened (#3625).
 */
export function InboxPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const { feedback: talks, external } = usePortalAccess();
  const may = useMemo(() => ({ talks, work: !external }), [talks, external]);
  const at = useInboxAddress(currentPath, onNavigate, may);
  const [writing, setWriting] = useState(false);
  const counts: Partial<Record<InboxTab, number>> = { waiting: useWaiting().data?.total, work: useMyWorkCount(may.work).data?.due, notifications: useUnreadNotificationCount().data?.unread };
  const list: TabProps = { state: at.state, onState: at.onState, hrefOf: at.hrefOf, onConversation: at.onConversation };
  const posted = (id: string) => {
    setWriting(false);
    at.onConversation(id);
  };
  const shown = useMemo(() => INBOX_TABS.filter((t) => hasTab(t.id, may)), [may]);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <PageHeader title="Inbox" />
      <Tabs value={at.tab} onValueChange={(t) => at.onTab(t as InboxTab)} className="gap-3">
        <TabsList aria-label="Inbox sections">
          {shown.map((t) => <TabsTrigger key={t.id} value={t.id}>{t.label}<Count n={counts[t.id]} /></TabsTrigger>)}
        </TabsList>
        <TabsContent value="waiting"><WaitingTab open={at.open} onConversation={at.onConversation} onNavigate={onNavigate} /></TabsContent>
        {may.work && <TabsContent value="work"><MyWork location={currentPath} onNavigate={onNavigate} /></TabsContent>}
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
