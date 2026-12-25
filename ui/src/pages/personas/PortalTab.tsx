import * as React from "react";

import { useFolderGrants, usePersonaReport, type PersonaPage } from "@/api/admin/hooks/personaPages";
import { Button } from "@/components/ui/button";
import { CLEAR_OF_BAR } from "@/components/ui/rule-parts";
import { NotLoaded, Note } from "@/components/ui/say";
import { cn } from "@/lib/utils";
import { PortalSettings } from "./PortalSettings";
import { Elsewhere, PortalSummary } from "./PortalSummary";
import { readPortal, samePortal, valuesOf, type PortalDraft } from "./portalWords";
import { SaveBar, usePartDraft, type Changed } from "./SaveBar";

const changed = (p: PersonaPage, was: PortalDraft, now: PortalDraft): Changed[] => {
  const before = valuesOf(p.for, was);
  return valuesOf(p.for, now).flatMap((v, i) => (v.value === before[i]!.value ? [] : [{ id: v.id, text: v.label, names: [`${before[i]!.value}, then ${v.value}`] }]));
};

const differ = (was: PersonaPage, theirs: PersonaPage) => {
  const now = valuesOf(theirs.for, readPortal(theirs));
  return changed(theirs, readPortal(was), readPortal(theirs)).map((c) => ({ label: c.text, theirs: now.find((v) => v.id === c.id)!.value }));
};

const INTRO = {
  internal: "What these people see and do in the portal. What their assistants can do is set under “Tools and connections”.",
  external: "What these people can do in the portal. They have no assistant here.",
  program: "What this program may do in the portal. What it can call is set under “Tools and connections”.",
};

/** What the people of a persona can do in the portal, and everything it allows in one place (#3483). */
export function PortalTab({ p, go, onTab }: { p: PersonaPage; go: (path: string) => void; onTab: (tab: string) => void }) {
  const report = usePersonaReport(p.persona);
  const grants = useFolderGrants(p.name);
  const summary = React.useRef<HTMLDivElement>(null);
  const draft = usePartDraft<PortalDraft>({ p, read: readPortal, same: samePortal, parts: (portal) => ({ portal }), said: "It is saved. It counts from the next page that each person opens.", differ });
  const folders = grants.data ?? [];
  const toSummary = () => {
    summary.current?.scrollIntoView({ block: "start" });
    summary.current?.focus({ preventScroll: true });
  };
  return (
    <div className={cn("grid grid-cols-[minmax(0,1fr)] gap-3.5", CLEAR_OF_BAR)}>
      {p.administrator && <Note title="Administrators have every part of the portal.">Nothing can be taken away here. Their tools and connections still follow the rules on the other pages.</Note>}
      <p>{INTRO[p.for]} <Button type="button" variant="link" size="text" className="lg:hidden" onClick={toSummary}>See what the persona allows</Button></p>
      {grants.isError && <NotLoaded small what="The folders in Global that they can write to" onRetry={() => void grants.refetch()} />}
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3.5 lg:grid-cols-[minmax(0,1fr)_minmax(0,24rem)]">
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5" inert={draft.saving}><PortalSettings p={p} value={draft.value} report={report.data} grants={folders} go={go} onChange={p.administrator || !p.editable ? undefined : draft.set} /></div>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
          <div ref={summary} tabIndex={-1} className="scroll-mt-3 outline-none"><PortalSummary p={p} was={draft.base} now={draft.value} report={report} grants={folders} onTab={onTab} /></div>
          <Elsewhere p={p} report={report.data} go={go} />
        </div>
      </div>
      <SaveBar draft={draft} p={p} changes={changed(p, draft.base, draft.value)} none="Nothing changes for anybody." failed="It was not saved" />
    </div>
  );
}
