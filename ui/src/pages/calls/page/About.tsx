import type { ReactNode } from "react";
import { AtSign } from "lucide-react";

import type { CallPage as Page } from "@/api/portal/hooks/calls";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { SideFact } from "@/components/ui/detail-fact";
import { SideCard } from "@/components/ui/detail-parts";
import { Gap, ItemLink, When } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { formatBytes } from "@/lib/format";
import { formatUser } from "@/lib/formatUser";
import { inBase } from "@/lib/inApp";
import { displayRef } from "@/lib/refScheme";
import { useAuthStore } from "@/stores/auth";
import { sessionPath } from "../../sessions/words";
import { callerOf } from "../words";

type Navigate = (path: string) => void;

/** Who ran it, when, in which session and with what, and how to give it to an assistant. */
export function About({ all, page, onNavigate }: { all: boolean; page: Page; onNavigate: Navigate }) {
  const { session_id: session } = page;
  const path = session && sessionPath(all, session);
  return (
    <SideCard>
      <h2 className="font-semibold">About this call</h2>
      <SideFact label="Who"><Caller page={page} /></SideFact>
      <SideFact label="When"><When at={page.created_at} /></SideFact>
      <SideFact label="Session">{path ? <ItemLink name={page.session_title || "Open its session"} href={inBase(path)} onOpen={() => onNavigate(path)} /> : <Gap kind="none">Not part of a session</Gap>}</SideFact>
      {page.connection && <SideFact label="Connection">{page.connection}</SideFact>}
      <SideFact label="Tool">{page.tool_title}</SideFact>
      {all && page.persona && <SideFact label="Persona">{page.persona}</SideFact>}
      <SideFact label="Sent back">{sentBack(page)}</SideFact>
      <Button type="button" variant="outline" onClick={() => copyText(displayRef(page.reference), "The reference")}><AtSign aria-hidden />Copy the reference</Button>
      <p className="text-xs text-muted-foreground">Paste it to an assistant, and it uses exactly this call.</p>
    </SideCard>
  );
}

const sentBack = ({ outcome, response_chars: size }: Page): ReactNode => (outcome === "failed" ? "Nothing" : formatBytes(size));

function Caller({ page }: { page: Page }) {
  const caller = callerOf(page);
  const me = useAuthStore((s) => s.user?.email ?? "").toLowerCase();
  const name = useName(caller);
  if (caller && caller.toLowerCase() === me) return <>You</>;
  return <>{name ?? (caller ? formatUser(caller) : <Gap kind="unknown" />)}</>;
}
