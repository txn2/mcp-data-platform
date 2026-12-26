import * as React from "react";

import type { SourceKind } from "@/api/admin/hooks/webhookList";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { KINDS } from "../words";
import { useSourceEditor } from "./context";

export type NewKind = Exclude<SourceKind, "form">;

const FROM: Record<NewKind, { title: string; about: string; need: string }> = {
  http: { title: "Posted requests", about: "Another system sends each event to an address of the portal.", need: "a system that can send to an address, and a secret" },
  imap: { title: "A mailbox", about: "Each message from a sender that you allow becomes an event.", need: "the mail server, a user and a password" },
  postgres: { title: "A database", about: "What an application writes to its own database becomes events.", need: "the connection of the database, and a table or a channel" },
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
    <SectionCard title="Where do the events come from?">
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
      <p className="mt-2.5 text-xs text-muted-foreground">A form gets its source by itself, when an automation takes its answers.</p>
    </SectionCard>
  );
}

const KEPT = ["Take events"];

/** Where the events come from, with the way back to the choice. */
export function KindRow({ form, changes, onKind }: { form?: string; changes: string[]; onKind?: () => void }) {
  const { kind } = useSourceEditor();
  const [asked, setAsked] = React.useState(false);
  const { title, about } = kind === "form" ? { title: "A form", about: form ? `Each answer to the form “${form}” becomes an event.` : "Each answer to the form becomes an event." } : FROM[kind];
  const change = () => (changes.some((c) => !KEPT.includes(c)) ? setAsked(true) : onKind?.());
  return (
    <section aria-label="Kind" className="flex items-center gap-2.5 rounded-lg border bg-card p-3">
      <KindIcon kind={kind} />
      <div className="min-w-0 flex-1"><b className="font-semibold">{title}</b><p className="text-xs text-muted-foreground">{about}</p></div>
      {onKind && <Button type="button" variant="outline" aria-label="Change where the events come from" onClick={change}>Change</Button>}
      {asked && (
        <ConfirmDialog
          open onOpenChange={(open) => !open && setAsked(false)} title="Choose another kind?" confirmLabel="Choose another kind" cancelLabel="Keep this kind"
          description={`What you entered for “${title}” is removed. The name and the connection stay.`} onConfirm={onKind}
        />
      )}
    </section>
  );
}
