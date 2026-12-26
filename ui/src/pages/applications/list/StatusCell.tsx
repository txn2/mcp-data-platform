import type { AppNote, AppRow } from "@/api/applications/list";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Status } from "@/components/ui/status";
import { sayWhen } from "@/lib/values";
import { NOTE_TONE, sayNote } from "../words";

const LATE = 5 * 60_000;

/** When its counts are from, where they are not of now. */
export function sayRead({ counts_state, counts_read_at }: AppRow): string {
  if (!counts_read_at) return "";
  const old = Date.now() - new Date(counts_read_at).getTime() > LATE;
  if (counts_state === "read" && !old) return "";
  const from = `Counted ${sayWhen(new Date(counts_read_at))}`;
  return counts_state === "reading" ? `${from}. It is being counted again` : from;
}

/** The most serious thing first, which opens where it is put right, then the others in a menu, and when they were counted. */
export function StatusCell({ app, wayOf }: { app: AppRow; wayOf: (note: AppNote) => Action | undefined }) {
  const [first, ...others] = app.notes ?? [];
  if (!first) return null;
  const read = sayRead(app);
  const main = wayOf(first);
  const status = <Status word={sayNote(first)} tone={NOTE_TONE[first.kind]} />;
  const more = others.map((note): Action => {
    const way = wayOf(note);
    return { id: `${note.kind}${note.environment ?? ""}`, label: sayNote(note), hint: way?.label, icon: way?.icon, onSelect: () => way?.onSelect() };
  });
  return (
    <>
      <span className="flex min-w-0 items-center gap-1">
        {main ? <Button type="button" variant="ghost" size="xs" className="-ml-2 min-w-0 shrink truncate font-normal" title={main.label} aria-label={`${sayNote(first)}. ${main.label}`} onClick={() => main.onSelect()}>{status}</Button> : <span className="min-w-0 truncate">{status}</span>}
        {more.length > 0 && <ActionMenu text={`+${others.length}`} label={`${others.length} more to know about ${app.name}`} groups={[more]} />}
      </span>
      {read && <span className="block truncate text-xs text-muted-foreground">{read}</span>}
    </>
  );
}
