import { useState } from "react";
import { Check } from "lucide-react";

import { useAccount, type Account, type OwnPersona } from "@/api/portal/hooks/account";
import { useAskPage } from "@/api/portal/hooks/accessRequests";
import { AskForAccess } from "@/components/access/AskForAccess";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { sayNumber } from "@/lib/values";
import type { UserProfile } from "@/stores/auth";
import { isEverybodys, whereFrom } from "./words";

const FIRST = 5;

/** What each persona of the reader gives them, and asking for more (#3434). */
export function WhatYouCanUse({ user, onNavigate }: { user: UserProfile; onNavigate: (path: string) => void }) {
  const account = useAccount();
  return (
    <SectionCard title="What you can use">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <p className="text-muted-foreground">Your personas decide which parts of the portal and which data you see.</p>
        {account.data && <Personas account={account.data} />}
        {account.isPending && <>{user.persona && <b>{user.persona}</b>}<LoadingRows rows={3} /></>}
        {!account.data && !account.isPending && <NotLoaded small what="This part" onRetry={() => void account.refetch()} />}
        {user.is_admin ? <ByYourself onNavigate={onNavigate} /> : <More />}
      </div>
    </SectionCard>
  );
}

function Personas({ account }: { account: Account }) {
  const [all, setAll] = useState(false);
  const { personas } = account;
  if (personas.length === 0) return <p><b>You have no persona yet,</b> so most sections are not there. Ask an administrator for access.</p>;
  return (
    <>
      <ul className="grid divide-y border-y">{(all ? personas : personas.slice(0, FIRST)).map((p) => <Persona key={p.name} of={p} />)}</ul>
      {personas.length > FIRST && <Button type="button" variant="link" className="justify-self-start px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayNumber(personas.length)}`}</Button>}
      <p className="text-muted-foreground empty:hidden">{whereFrom(account)}</p>
    </>
  );
}

function Persona({ of }: { of: OwnPersona }) {
  return (
    <li className="grid gap-0.5 py-2.5 wrap-anywhere">
      <b>{of.display_name || of.name}</b>
      {of.description && <span>{of.description}</span>}
      {of.sections.length > 0 && <span className="text-xs text-muted-foreground">Sections: {of.sections.map((s) => s.name).join(", ")}</span>}
      {isEverybodys(of) && <span className="text-xs text-muted-foreground">Everybody has this one.</span>}
    </li>
  );
}

function ByYourself({ onNavigate }: { onNavigate: (path: string) => void }) {
  return (
    <p className="text-muted-foreground">
      You are an administrator, so you can change personas yourself, under <Button type="button" variant="link" size="text" onClick={() => onNavigate("/admin/users")}>Users</Button>.
    </p>
  );
}

const PORTAL = { type: "portal" } as const;

/** Asks the administrators, or shows the request that waits. */
function More() {
  const asked = Boolean(useAskPage(PORTAL).data?.pending);
  const [open, setOpen] = useState(false);
  const close = () => setOpen(false);
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
      {asked && <span className="text-muted-foreground"><Check aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />You asked for more access. The answer arrives in your Inbox.</span>}
      <Button type="button" variant={asked ? "link" : "outline"} className={asked ? "px-0" : undefined} onClick={() => setOpen(true)}>{asked ? "See your request…" : "Ask for more access…"}</Button>
      <Sheet open={open} kind="small" title={asked ? "Your request for more access" : "Ask for more access"} about="The administrators get your request." onClose={close}>
        <AskForAccess target={PORTAL}><Button type="button" variant="ghost" onClick={close}>Cancel</Button></AskForAccess>
      </Sheet>
    </div>
  );
}
