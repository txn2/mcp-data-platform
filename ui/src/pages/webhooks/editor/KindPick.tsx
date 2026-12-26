import * as React from "react";

import type { SourceKind } from "@/api/admin/hooks/webhookList";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { KINDS } from "../words";
import { useSourceEditor } from "./context";

export type NewKind = Exclude<SourceKind, "form">;

const FROM: Record<NewKind, { title: string; about: string; need: string }> = {
  http: { title: "HTTP requests", about: "Another system sends each event to a URL of the portal.", need: "a system that can send HTTP requests, and a secret" },
  imap: { title: "Mailbox", about: "Each message from an allowed sender becomes an event.", need: "the mail server, a username and a password" },
  postgres: { title: "Database", about: "Rows or notifications from the database of an application become events.", need: "a connection to the database, and a table or a channel" },
};
const KIND_LIST = Object.keys(FROM) as NewKind[];
export const isNewKind = (kind: string): kind is NewKind => kind in FROM;

function KindIcon({ kind }: { kind: SourceKind }) {
  const Icon = KINDS[kind].icon;
  return <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-muted text-soft-foreground"><Icon className="size-4.5" aria-hidden /></span>;
}

/** The first question for a new source, and what one needs for each answer. */
export function KindPick({ onChoose }: { onChoose: (kind: NewKind) => void }) {
  return (
    <SectionCard title="Source type">
      <ul className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,15rem),1fr))] gap-2.5">
        {KIND_LIST.map((kind) => (
          <li key={kind} className="grid">
            <Button type="button" variant="outline" wrap className="h-full items-start justify-start gap-2.5 p-3 font-normal" onClick={() => onChoose(kind)}>
              <KindIcon kind={kind} />
              <span className="grid gap-0.5"><span className="font-semibold">{FROM[kind].title}</span><span>{FROM[kind].about}</span><span className="text-xs text-muted-foreground">You need {FROM[kind].need}.</span></span>
            </Button>
          </li>
        ))}
      </ul>
      <p className="mt-2.5 text-xs text-muted-foreground">Sources for forms are created automatically when an automation uses the answers.</p>
    </SectionCard>
  );
}

const KEPT = ["Receive events"];

/** Where the events come from, with the way back to the choice. */
export function KindRow({ form, changes, onKind }: { form?: string; changes: string[]; onKind?: () => void }) {
  const { kind } = useSourceEditor();
  const [asked, setAsked] = React.useState(false);
  const { title, about } = kind === "form" ? { title: "Form", about: form ? `Each submission of the form “${form}” becomes an event.` : "Each submission of the form becomes an event." } : FROM[kind];
  const change = () => (changes.some((c) => !KEPT.includes(c)) ? setAsked(true) : onKind?.());
  return (
    <section aria-label="Type" className="flex items-center gap-2.5 rounded-lg border bg-card p-3">
      <KindIcon kind={kind} />
      <div className="min-w-0 flex-1"><b className="font-semibold">{title}</b><p className="text-xs text-muted-foreground">{about}</p></div>
      {onKind && <Button type="button" variant="outline" aria-label="Change source type" onClick={change}>Change</Button>}
      {asked && (
        <ConfirmDialog
          open onOpenChange={(open) => !open && setAsked(false)} title="Change source type?" confirmLabel="Change type" cancelLabel="Cancel"
          description={`The information you entered for “${title}” is removed. The name and the connection are kept.`} onConfirm={onKind}
        />
      )}
    </section>
  );
}
