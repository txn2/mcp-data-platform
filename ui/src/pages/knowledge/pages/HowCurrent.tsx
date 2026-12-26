import { useState } from "react";
import { Check, MessageSquare } from "lucide-react";

import { changedSince, toastWithUndo } from "@/api/changes";
import { undoOf } from "@/api/portal/hooks/insights";
import { useName } from "@/api/portal/hooks/names";
import { confirmPage, usePagesRefresh, type PageFacts } from "@/api/portal/hooks/pages";
import type { KnowledgePage } from "@/api/portal/types";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { toast } from "@/lib/toast";
import { sayDate, sayWhen } from "@/lib/values";
import { messageOf } from "../parts/sending";
import { authorOf } from "./words";

/** Says that nobody looked at the page for long, and lets a writer say that it is right. */
export function OldNote({ page, facts, writes, onAsk }: { page: KnowledgePage; facts?: PageFacts; writes: boolean; onAsk?: () => void }) {
  const refresh = usePagesRefresh();
  const [busy, setBusy] = useState(false);
  if (!facts?.old) return null;
  const confirm = async () => {
    setBusy(true);
    try {
      const done = await confirmPage(page.id, page.current_version);
      await refresh();
      toastWithUndo("You said that it is still right", undoOf(done.undo), () => void refresh());
    } catch (error) {
      const newer = changedSince(error) !== null;
      if (newer) await refresh();
      toast({ text: newer ? "It was not noted: somebody changed this page while you were reading it. This is the new text." : `It was not noted: ${messageOf(error)}` });
    } finally {
      setBusy(false);
    }
  };
  return (
    <Note tone="warn" title={`Nobody has changed this page since ${sayDate(new Date(facts.confirmed_at ?? page.updated_at))}.`}>
      <p>It may still be right.</p>
      <div className="mt-1.5 flex flex-wrap gap-2">
        {writes && <Button type="button" variant="outline" busy={busy && "Saving…"} onClick={() => void confirm()}><Check aria-hidden />It is still right</Button>}
        {onAsk && <Button type="button" variant="outline" onClick={onAsk}><MessageSquare aria-hidden />Ask about it</Button>}
      </div>
    </Note>
  );
}

/** Who changed the page, when, and who said since that it is right. */
export function ChangedLine({ page, facts, onVersions }: { page: KnowledgePage; facts?: PageFacts; onVersions?: () => void }) {
  const by = useName(page.updated_by);
  const confirmed = useName(facts?.confirmed_by) ?? facts?.confirmed_by;
  const version = `Version ${page.current_version}`;
  return (
    <>
      {page.vendor_catalog
        ? <><bdi>{authorOf(page, by)}</bdi><span>As of <When at={page.updated_at} /></span></>
        : <span><bdi>{authorOf(page, by)}</bdi> changed it <When at={page.updated_at} /></span>}
      {onVersions ? <Button type="button" variant="link" className="-mx-1 px-1 md:h-auto" title="See what changed, and go back" onClick={onVersions}>{version}</Button> : <span>{version}</span>}
      {facts?.confirmed_at && <span><bdi>{confirmed}</bdi> said {sayWhen(new Date(facts.confirmed_at))} that it is still right</span>}
    </>
  );
}
