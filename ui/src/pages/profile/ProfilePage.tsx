import { useState } from "react";
import { LogOut } from "lucide-react";

import { useMailboxPasswords, type MailboxPasswordCard } from "@/api/portal/hooks/mailboxPasswords";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { PersonPicture } from "@/components/ui/values";
import { askToLeave } from "@/lib/navigationGuard";
import { shownAddress, useAuthStore } from "@/stores/auth";
import { AccountCard } from "./AccountCard";
import { MailboxCard } from "./MailboxCard";
import { WhatYouCanUse } from "./WhatYouCanUse";

const NONE: MailboxPasswordCard[] = [];
const waits = (c: MailboxPasswordCard) => !c.set;

/** The mailboxes in the order the page began with, so that a card does not move away once its password is saved. */
function useMailboxes() {
  const cards = useMailboxPasswords().data?.cards ?? NONE;
  const [order, setOrder] = useState<{ needed: boolean; names: string[] }>();
  if (!order && cards.length > 0) setOrder({ needed: cards.some(waits), names: [...cards.filter(waits), ...cards.filter((c) => !waits(c))].map((c) => c.source) });
  const placed = [...cards].sort((a, b) => (order ? order.names.indexOf(a.source) - order.names.indexOf(b.source) : 0));
  return { cards: placed, first: order?.needed ?? false };
}

/** The account the reader is signed in with and what it opens (#2215, #3434), with the passwords of mailboxes they were asked for (#3129). */
export function ProfilePage({ onNavigate }: { onNavigate: (path: string) => void }) {
  const user = useAuthStore((s) => s.user);
  const logout = useAuthStore((s) => s.logout);
  const { cards, first } = useMailboxes();
  if (!user) return null;
  const who = shownAddress(user) || user.user_id;
  const boxes = cards.map((c) => <MailboxCard key={c.source} card={c} named={cards.length > 1} />);
  return (
    <div className="@container grid grid-cols-[minmax(0,1fr)] gap-4">
      <PageHeader
        title="Profile"
        subtitle={<span className="flex min-w-0 items-center gap-2"><PersonPicture email={who} size="large" /><span className="min-w-0 text-foreground">{who}</span></span>}
        actions={<Button type="button" variant="outline" onClick={() => askToLeave(logout)}><LogOut aria-hidden />Sign out</Button>}
      />
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3.5 @4xl:grid-cols-[minmax(0,2.2fr)_minmax(0,1fr)]">
        {first && boxes.length > 0 && <div className={COLUMN}>{boxes}</div>}
        <div className="@4xl:col-start-2 @4xl:row-span-2 @4xl:row-start-1"><AccountCard user={user} onNavigate={onNavigate} /></div>
        <div className={COLUMN}>
          <WhatYouCanUse user={user} onNavigate={onNavigate} />
          {!first && boxes}
        </div>
      </div>
    </div>
  );
}

const COLUMN = "grid grid-cols-[minmax(0,1fr)] gap-3.5 @4xl:col-start-1";
