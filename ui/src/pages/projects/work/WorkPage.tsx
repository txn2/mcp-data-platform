import { useState, type ReactNode } from "react";
import { AlertTriangle, Archive, ArchiveRestore, ArrowLeft, Layers } from "lucide-react";
import { ApiError } from "@/api/portal/client";
import type { ProjectView } from "@/api/portal/hooks/projects";
import { useArchiveItems, useBoard, useChangeWork, useWork, WORK_STATES, type Board, type Epic, type WorkChange, type WorkItem, type WorkPatch, type WorkState } from "@/api/portal/hooks/work";
import { FeedbackButton } from "@/components/feedback/FeedbackButton";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { errorText, formatDate } from "../projectFormat";
import { NewEpicDialog, PersonSelect } from "./NewWorkDialogs";
import { NotFound, teamOf } from "./WorkParts";
import { StateIcon } from "./StateIcon";
import { RefusalToast, useMoves, type Moves } from "./useMoves";
import { Avatar } from "./WorkBoard";
import { changeText, dueText, EPIC_STATUS_LABEL, OUTCOME_LABEL, person, progress, STATE_LABEL } from "./workModel";

type Nav = (path: string, opts?: { replace?: boolean }) => void;

const SELECT = "h-8 w-full rounded-md border bg-background px-2 text-sm";

// WorkPage is one work item or one epic of a project (#3260): its text, its
// properties, each changed where it is shown, its history, and its discussion.
// A reference the reader cannot open answers as one that does not exist.
export function WorkPage({ view, reference, onNavigate }: { view: ProjectView; reference: string; onNavigate: Nav }) {
  const { data, error, isLoading } = useWork(view.id, reference);
  const board = `/projects/${encodeURIComponent(view.id)}/work`;
  if (error) {
    if (error instanceof ApiError && error.status !== 404) return <Failure text={error.message} />;
    return <NotFound what="Work item not found" />;
  }
  if (isLoading || !data) return <p className="text-sm text-muted-foreground">Loading…</p>;
  const archived = !!data.work_item?.archived_at;
  return (
    <div className="space-y-4">
      <button type="button" className="inline-flex items-center gap-1 text-sm text-primary hover:underline" onClick={() => onNavigate(archived ? `${board}?view=archive` : board)}>
        <ArrowLeft className="size-3.5" aria-hidden="true" />
        {archived ? "Open the archive" : "Open on the board"}
      </button>
      {data.work_item && <ItemPage item={data.work_item} view={view} onNavigate={onNavigate} />}
      {data.epic && <EpicPage epic={data.epic} view={view} onNavigate={onNavigate} />}
    </div>
  );
}

function Failure({ text }: { text: string | null }) {
  if (!text) return null;
  return (
    <Alert variant="destructive">
      <AlertDescription>{text}</AlertDescription>
    </Alert>
  );
}

/**
 * useSetter changes one property of an epic or a work item against the version
 * shown, and keeps why a change was refused: a change someone made since is a
 * 409 saying who made it and what it was. The page then reads again, so the
 * field shows what is saved.
 */
function useSetter(project: string, id: string, version: number, fallback: string) {
  const change = useChangeWork();
  const [failure, setFailure] = useState<string | null>(null);
  const [refused, setRefused] = useState<WorkPatch | null>(null);
  const set = (patch: WorkPatch) => {
    setFailure(null);
    setRefused(null);
    change.mutate(
      { project, ref: id, patch: { ...patch, base_version: version } },
      {
        onError: (e) => {
          setFailure(errorText(e, fallback));
          setRefused(patch);
        },
      },
    );
  };
  return { set, failure, refused, dismiss: () => setFailure(null) };
}

/** rightsOn is what the reader does with an item of a board: an archived one is only read until it is restored (#3575). */
function rightsOn(board: Board | undefined, item: WorkItem) {
  return {
    epics: board?.epics ?? [],
    items: board?.items ?? [],
    canWrite: !!board?.can_write && !item.archived_at,
    canArchive: !!board?.can_archive,
    viewer: board?.can_write === false,
  };
}

function ItemPage({ item, view, onNavigate }: { item: WorkItem; view: ProjectView; onNavigate: Nav }) {
  const { data: board } = useBoard(view.id);
  const { epics, items, canWrite, canArchive, viewer } = rightsOn(board, item);
  const moves = useMoves({ all: items });
  return (
    <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_280px]">
      <div className="min-w-0 space-y-4">
        <p className="text-sm text-muted-foreground">
          {item.project_name} / {item.epic_title}
        </p>
        <ArchivedBanner item={item} project={view.id} canRestore={canArchive} />
        <TextBlock reference={item.reference} title={item.title} text={item.text ?? ""} version={item.version} canWrite={canWrite} project={view.id} id={item.id} onNavigate={onNavigate} />
        <History changes={item.history ?? []} epics={epics} />
        <Discussion item={item} canModerate={canWrite} />
      </div>
      <ItemProperties item={item} view={view} epics={epics} canWrite={canWrite} viewer={viewer} moves={moves} />
      {moves.dialog}
      <RefusalToast refusal={moves.refusal} onDismiss={moves.dismiss} onReload={moves.dismiss} />
    </div>
  );
}

function ItemProperties({ item, view, epics, canWrite, viewer, moves }: { item: WorkItem; view: ProjectView; epics: Epic[]; canWrite: boolean; viewer: boolean; moves: Moves }) {
  const { set, failure } = useSetter(view.id, item.id, item.version, "The work item was not changed");
  return (
    <aside aria-label="Properties" className="space-y-3 rounded-md border p-3 text-sm">
      <h3 className="font-medium">Properties</h3>
      <StateField item={item} shown={moves.shownState(item)} canWrite={canWrite} onMove={(s) => moves.request(item, s)} />
      <ItemPeople item={item} team={teamOf(view)} canWrite={canWrite} onSet={set} />
      <EpicField item={item} epics={epics} canWrite={canWrite} onSet={set} />
      <Field label="Reference">
        <span className="font-mono">{item.reference}</span>
      </Field>
      <Field label="Created">
        {formatDate(item.created_at)} by {person(item.created_by)}
      </Field>
      <Failure text={failure} />
      {viewer && !item.archived_at && <p className="text-xs text-muted-foreground">You are a viewer on this project. You can read it and join the discussion.</p>}
    </aside>
  );
}

/** Discussion is an item's threads, only read while it is archived. */
function Discussion({ item, canModerate }: { item: WorkItem; canModerate: boolean }) {
  return <FeedbackButton target={{ type: "knowledge_page", id: item.id }} canModerate={canModerate} readOnly={item.archived_at ? "This work item is archived. It can be discussed again once it is restored." : undefined} />;
}

/** ArchivedBanner marks an archived item with who archived it and when, and restores it for a Lead. */
function ArchivedBanner({ item, project, canRestore }: { item: WorkItem; project: string; canRestore: boolean }) {
  const restore = useArchiveItems(project, "restore");
  const failure = restore.error ? errorText(restore.error, "The work item was not restored.") : (restore.data?.refused[0]?.reason ?? null);
  if (!item.archived_at) return null;
  return (
    <section aria-label="Archived" className="space-y-2 rounded-md border bg-muted/30 px-3 py-2 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        <Archive className="size-4 flex-none text-muted-foreground" aria-hidden="true" />
        <p className="min-w-0 flex-1">
          <span className="font-medium">Archived</span> by {person(item.archived_by)} on {formatDate(item.archived_at)}. {canRestore ? "Restore it to change it or join its discussion." : "It can be read, not changed. A Lead can restore it."}
        </p>
        {canRestore && (
          <Button size="sm" variant="outline" disabled={restore.isPending} onClick={() => restore.mutate([item.reference])}>
            <ArchiveRestore aria-hidden="true" />
            {restore.isPending ? "Restoring…" : "Restore"}
          </Button>
        )}
      </div>
      <Failure text={failure} />
    </section>
  );
}

/** stateNote is what a Blocked item waits on, or how a Closed one ended. */
function stateNote(item: WorkItem): string {
  if (item.state === "closed") return item.outcome ? (OUTCOME_LABEL[item.outcome] ?? "") : "";
  if (item.state !== "blocked") return "";
  if (item.blocked_reason) return item.blocked_reason;
  return item.blocked_by ? `Blocked by ${item.blocked_by.reference} ${item.blocked_by.title}${item.blocked_by.archived ? " (Archived)" : ""}` : "";
}

function StateField({ item, shown, canWrite, onMove }: { item: WorkItem; shown: WorkState; canWrite: boolean; onMove: (s: WorkState) => void }) {
  const note = stateNote(item);
  return (
    <Field label="State">
      {canWrite ? (
        <select aria-label="State" className={SELECT} value={shown} onChange={(e) => onMove(e.target.value as WorkState)}>
          {WORK_STATES.map((s) => (
            <option key={s} value={s}>
              {STATE_LABEL[s]}
            </option>
          ))}
        </select>
      ) : (
        <span className="inline-flex items-center gap-1.5">
          <StateIcon state={item.state} />
          {STATE_LABEL[item.state]}
        </span>
      )}
      {note && <p className={`mt-1 text-xs ${item.state === "blocked" ? "text-destructive" : "text-muted-foreground"}`}>{note}</p>}
    </Field>
  );
}

function EpicField({ item, epics, canWrite, onSet }: { item: WorkItem; epics: Epic[]; canWrite: boolean; onSet: (p: WorkPatch) => void }) {
  const choices = epics.filter((e) => e.status === "open" || e.status === "active" || e.id === item.epic);
  if (!canWrite) return <Field label="Epic">{item.epic_title}</Field>;
  return (
    <Field label="Epic">
      <select aria-label="Epic" className={SELECT} value={item.epic} onChange={(e) => onSet({ epic: e.target.value })}>
        {choices.map((e) => (
          <option key={e.id} value={e.id}>
            {e.title}
          </option>
        ))}
      </select>
    </Field>
  );
}

function ItemPeople({ item, team, canWrite, onSet }: { item: WorkItem; team: string[]; canWrite: boolean; onSet: (p: WorkPatch) => void }) {
  const people = item.assignee && !team.includes(item.assignee) ? [...team, item.assignee] : team;
  return (
    <>
      <Field label="Assignee">
        {canWrite ? (
          <PersonSelect id="item-assignee" label="" none="Nobody" team={people} value={item.assignee ?? ""} onChange={(v) => onSet({ assignee: v })} />
        ) : (
          <span className="flex items-center gap-1.5">
            <Avatar email={item.assignee} />
            {item.assignee ?? "Nobody"}
          </span>
        )}
        {item.assignee_off_team && <p className="mt-1 text-xs text-amber-700 dark:text-amber-400">Not on the team: they can no longer open this project.</p>}
      </Field>
      <DueField due={item.due} late={item.late} canWrite={canWrite} onSet={(due) => onSet({ due })} />
    </>
  );
}

function DueField({ due, late, canWrite, onSet }: { due?: string; late: boolean; canWrite: boolean; onSet: (due: string) => void }) {
  return (
    <Field label="Due">
      {canWrite ? <Input aria-label="Due" type="date" className="h-8" value={due ?? ""} onChange={(e) => onSet(e.target.value)} /> : <span>{dueText(due) || "No due date"}</span>}
      {late && (
        <p className="mt-1 inline-flex items-center gap-1 text-xs text-amber-700 dark:text-amber-400">
          <AlertTriangle className="size-3" aria-hidden="true" />
          Late, due {dueText(due)}
        </p>
      )}
    </Field>
  );
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="space-y-1">
      <div className="text-xs text-muted-foreground">{label}</div>
      <div>{children}</div>
    </div>
  );
}

/**
 * TextBlock is an epic's or a work item's title and text, edited against the
 * version shown: a change made meanwhile refuses the save and says so.
 */
function TextBlock(p: { reference: string; title: string; text: string; version: number; canWrite: boolean; project: string; id: string; onNavigate: Nav }) {
  const change = useChangeWork();
  const [editing, setEditing] = useState<{ title: string; text: string; version: number } | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const save = () => {
    if (!editing) return;
    change.mutate(
      { project: p.project, ref: p.id, patch: { title: editing.title, text: editing.text, base_version: editing.version } },
      {
        onSuccess: () => setEditing(null),
        onError: (e) => setFailure(`Nothing was saved. ${errorText(e, "The text could not be saved.")}`),
      },
    );
  };
  if (editing) {
    return (
      <div className="space-y-2">
        <Input aria-label="Title" value={editing.title} onChange={(e) => setEditing({ ...editing, title: e.target.value })} />
        <Textarea aria-label="Text" rows={10} value={editing.text} onChange={(e) => setEditing({ ...editing, text: e.target.value })} />
        <Failure text={failure} />
        <div className="flex gap-2">
          <Button size="sm" disabled={change.isPending || !editing.title.trim()} onClick={save}>
            Save
          </Button>
          <Button size="sm" variant="outline" onClick={() => setEditing(null)}>
            Cancel
          </Button>
        </div>
      </div>
    );
  }
  return (
    <div className="space-y-2">
      <div className="flex items-start gap-2">
        <h2 className="flex-1 text-xl font-semibold">
          <span className="mr-2 font-mono text-base text-muted-foreground">{p.reference}</span>
          {p.title}
        </h2>
        {p.canWrite && (
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              setFailure(null);
              setEditing({ title: p.title, text: p.text, version: p.version });
            }}
          >
            Edit
          </Button>
        )}
      </div>
      {p.text ? <MarkdownRenderer content={p.text} bare onNavigate={p.onNavigate} /> : <p className="text-sm text-muted-foreground">No description.</p>}
    </div>
  );
}

function History({ changes, epics }: { changes: WorkChange[]; epics: Epic[] }) {
  if (changes.length === 0) return null;
  return (
    <section aria-label="History" className="space-y-1.5">
      <h3 className="text-sm font-medium">History</h3>
      <ol className="space-y-1 text-sm text-muted-foreground">
        {changes.map((c, i) => (
          <li key={`${c.at}-${i}`}>
            <span className="text-foreground">{person(c.actor)}</span>
            {c.agent && " (an agent for them)"} {changeText(c, epics)} · {formatDate(c.at)}
          </li>
        ))}
      </ol>
    </section>
  );
}

function EpicPage({ epic, view, onNavigate }: { epic: Epic; view: ProjectView; onNavigate: Nav }) {
  const { data: board } = useBoard(view.id, { epic: epic.id });
  const canWrite = !!board?.can_write;
  const { set, failure, refused, dismiss } = useSetter(view.id, epic.id, epic.version, "The epic was not changed");
  const [adding, setAdding] = useState(false);
  return (
    <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_280px]">
      <div className="min-w-0 space-y-4">
        <p className="inline-flex items-center gap-1.5 text-sm text-muted-foreground">
          <Layers className="size-3.5" aria-hidden="true" />
          {epic.perpetual ? "Ongoing epic" : "Epic"} in {epic.project_name}
        </p>
        <TextBlock reference={epic.reference} title={epic.title} text={epic.text ?? ""} version={epic.version} canWrite={canWrite} project={view.id} id={epic.id} onNavigate={onNavigate} />
        <EpicItems epic={epic} items={board?.items ?? []} onOpen={(it) => onNavigate(`/projects/${encodeURIComponent(view.id)}/work/${encodeURIComponent(it.reference)}`)} />
        <History changes={epic.history ?? []} epics={[]} />
        <FeedbackButton target={{ type: "knowledge_page", id: epic.id }} canModerate={canWrite} />
      </div>
      <aside aria-label="Properties" className="space-y-3 rounded-md border p-3 text-sm">
        <h3 className="font-medium">Properties</h3>
        <EpicProperties epic={epic} team={teamOf(view)} canWrite={canWrite} onSet={set} />
        {refused?.status === "archived" ? <NotArchived text={failure} onAdd={() => setAdding(true)} onDismiss={dismiss} /> : <Failure text={failure} />}
      </aside>
      {adding && <NewEpicDialog project={view.id} team={teamOf(view)} ongoing onClose={() => setAdding(false)} onCreated={(e) => onNavigate(`/projects/${encodeURIComponent(view.id)}/work/${encodeURIComponent(e.reference)}`)} />}
    </div>
  );
}

/** NotArchived is an archive the platform refused, as a project keeps one active ongoing epic, with the way to add another. */
function NotArchived({ text, onAdd, onDismiss }: { text: string | null; onAdd: () => void; onDismiss: () => void }) {
  if (!text) return null;
  return (
    <div role="alert" className="space-y-2 rounded-md border border-l-4 border-l-destructive p-3">
      <div className="font-medium">Not archived</div>
      <p className="text-muted-foreground">{text}</p>
      <div className="flex gap-1.5">
        <Button size="sm" variant="outline" onClick={onAdd}>
          New ongoing epic
        </Button>
        <Button size="sm" variant="ghost" onClick={onDismiss}>
          Dismiss
        </Button>
      </div>
    </div>
  );
}

/** epicProgress is how far an epic's work is, in words. */
function epicProgress(epic: Epic): string {
  if (epic.perpetual) return `${epic.counts.open} open, ${epic.counts.closed_lately} closed in the last 14 days`;
  return `${epic.counts.closed} of ${epic.counts.total} closed, ${progress(epic)}%`;
}

function EpicProperties({ epic, team, canWrite, onSet }: { epic: Epic; team: string[]; canWrite: boolean; onSet: (p: WorkPatch) => void }) {
  const statuses = epic.perpetual ? ["active", "archived"] : ["open", "closed"];
  return (
    <>
      <Field label="Status">
        {canWrite ? (
          <select aria-label="Status" className={SELECT} value={epic.status} onChange={(e) => onSet({ status: e.target.value as Epic["status"] })}>
            {statuses.map((s) => (
              <option key={s} value={s}>
                {EPIC_STATUS_LABEL[s]}
              </option>
            ))}
          </select>
        ) : (
          EPIC_STATUS_LABEL[epic.status]
        )}
      </Field>
      <Field label="Owner">
        {canWrite ? <PersonSelect id="epic-owner-field" label="" none="Nobody" team={team} value={epic.owner ?? ""} onChange={(v) => onSet({ owner: v })} /> : (epic.owner ?? "Nobody")}
      </Field>
      {!epic.perpetual && <DueField due={epic.due} late={epic.late} canWrite={canWrite} onSet={(due) => onSet({ due })} />}
      <Field label="Progress">{epicProgress(epic)}</Field>
      {epic.sub_project && <Field label="Led to sub-project">{epic.sub_project.name}</Field>}
      <Field label="Reference">
        <span className="font-mono">{epic.reference}</span>
      </Field>
      {epic.perpetual && <p className="border-t pt-2.5 text-xs text-muted-foreground">An ongoing epic has no due date and is never closed. It is active or archived. Archive it when its work stops.</p>}
    </>
  );
}

function EpicItems({ epic, items, onOpen }: { epic: Epic; items: WorkItem[]; onOpen: (it: WorkItem) => void }) {
  return (
    <section aria-label="Work items" className="space-y-1.5">
      <h3 className="text-sm font-medium">
        Work items <span className="font-normal text-muted-foreground">{epic.counts.open} open</span>
      </h3>
      {epic.at_risk.map((r) => (
        <p key={r.id} className="inline-flex items-center gap-1 text-xs text-amber-700 dark:text-amber-400">
          <AlertTriangle className="size-3" aria-hidden="true" />
          {r.reference} is due {dueText(r.due)}, after the epic
        </p>
      ))}
      {items.length === 0 && <p className="text-sm text-muted-foreground">No work items on the board in this epic.</p>}
      <ul className="divide-y rounded-md border">
        {items.map((it) => (
          <li key={it.id} className="flex items-center gap-2 px-3 py-2 text-sm">
            <StateIcon state={it.state} />
            <span className="font-mono text-xs text-muted-foreground">{it.reference}</span>
            <button type="button" className="flex-1 truncate text-left hover:underline" onClick={() => onOpen(it)}>
              {it.title}
            </button>
            <Avatar email={it.assignee} />
            <span className="w-16 text-right font-mono text-xs text-muted-foreground">{dueText(it.due)}</span>
          </li>
        ))}
      </ul>
    </section>
  );
}
