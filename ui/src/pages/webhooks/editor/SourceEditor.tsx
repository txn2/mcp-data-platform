import { useState } from "react";
import { ArrowLeft } from "lucide-react";

import { ApiError } from "@/api/admin/client";
import { useSourcePage } from "@/api/admin/hooks/webhookList";
import { useSourceDetail } from "@/api/admin/hooks/webhookSource";
import type { WebhookSource } from "@/api/admin/types";
import { PageTitle } from "@/components/patterns/PageTitle";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { inBase } from "@/lib/inApp";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { PAGE, sourceAt } from "../words";
import { draftOf, newDraft } from "./draft";
import { isNewKind, KindPick, type NewKind } from "./KindPick";
import { SourceForm } from "./SourceForm";

type Go = (path: string) => void;

function Frame({ title, back, to, go, children }: { title: string; back: string; to: string; go: Go; children: React.ReactNode }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <div>
        <Button asChild variant="link" className="max-w-full px-0"><a href={inBase(to)} onClick={(e) => { e.preventDefault(); go(to); }}><ArrowLeft aria-hidden /><span className="truncate">{back}</span></a></Button>
        <PageTitle>{title}</PageTitle>
      </div>
      {children}
    </div>
  );
}

const asked = (path: string, name: string) => new URLSearchParams(path.split("?")[1] ?? "").get(name) ?? "";

/** Adding a source: where its events come from first, then its settings (#3491 to #3493). */
export function AddSource({ currentPath, onNavigate }: { currentPath: string; onNavigate: Go }) {
  const [kind, setKind] = useState<NewKind | null>(() => { const k = asked(currentPath, "kind"); return isNewKind(k) ? k : null; });
  // The name and the connection stay when another kind is chosen.
  const [kept, setKept] = useState({ name: "", connection: "" });
  useUnsavedChangesGuard(kind === null && kept.name !== "");
  return (
    <Frame title="New source" back="Webhooks" to={PAGE} go={onNavigate}>
      {kind
        ? <SourceForm key={kind} first={newDraft(kind, kept.name, kept.connection)} onKind={({ name, connection }) => { setKept({ name, connection }); setKind(null); }} onNavigate={onNavigate} back={PAGE} />
        : <KindPick onChoose={setKind} />}
    </Frame>
  );
}

const isGone = (error: Error | null) => error instanceof ApiError && error.status === 404;

/** Changing a source. Where its events come from, its name and its table stay. */
export function EditSource({ name, currentPath, onNavigate }: { name: string; currentPath: string; onNavigate: Go }) {
  // What was saved when the page was opened: a later answer does not change a form somebody works in.
  const [open, setOpen] = useState<WebhookSource | null>(null);
  const detail = useSourceDetail(name);
  const page = useSourcePage(name);
  if (!open && detail.isFetchedAfterMount && detail.data) setOpen(detail.data.source);
  const to = sourceAt(name);
  return (
    <Frame title={`Edit ${name}`} {...(isGone(detail.error) ? { back: "Webhooks", to: PAGE } : { back: name, to })} go={onNavigate}>
      {open
        ? <SourceForm first={draftOf(open)} saved={open} form={page.data?.form?.title} at={asked(currentPath, "at")} onNavigate={onNavigate} back={to} />
        : detail.error ? <Missing error={detail.error} onAgain={() => void detail.refetch()} go={onNavigate} /> : <Loading label="Opening the settings" />}
    </Frame>
  );
}

function Missing({ error, onAgain, go }: { error: Error; onAgain: () => void; go: Go }) {
  if (isGone(error)) return <Say title="There is no source with this name" actions={<Button type="button" onClick={() => go(PAGE)}>Back to Webhooks</Button>}>It was deleted, or the address is not right.</Say>;
  return <NotLoaded what="The settings of this source" onRetry={onAgain} />;
}
