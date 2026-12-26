import { useMemo, useState, type ReactNode } from "react";
import { Eye, RotateCcw, Trash2 } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";

import { toastWithUndo } from "@/api/changes";
import { useSteps } from "@/api/list";
import { againTrash, trashAgain, trashId, useChangeTrash, useEmptyTrash, useTrashList, type TrashKind, type TrashRow } from "@/api/portal/hooks/trash";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListFilter, type ListRow } from "@/components/ui/list";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import type { ListState, Nouns } from "@/lib/list";
import { sayPerson } from "@/lib/person";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { useListAddress } from "@/lib/useListAddress";
import { useSelection } from "@/lib/useSelection";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { AssetsFrame, type PageProps } from "../parts/AssetsFrame";
import { quoted } from "../parts/words";
import { TrashLook } from "./TrashLook";
import { itemsNamed, KINDS, kindOf, sayLeft, whatIsLost } from "./trashWords";
import { useEveryone, WhoseSwitch } from "./whose";

const ITEMS: Nouns = ["item", "items"];
const MOST = 500;
const SOON = 7;

const Left = ({ row }: { row: TrashRow }) => <span className={row.days_left <= SOON ? "font-medium text-warn" : undefined}>{sayLeft(row.days_left)}</span>;

type NameOf = (email: string) => string;

function columnsOf(nameOf: NameOf, everyone: boolean): ListColumn<TrashRow>[] {
  return [
    { id: "kind", label: "Kind", text: kindOf, width: 120, order: "text" },
    ...(everyone ? [{ id: "owner", label: "Owner", text: (r: TrashRow) => nameOf(r.owner_email ?? ""), width: 130, order: "text" as const }] : []),
    { id: "deleted_by", label: "Deleted by", text: (r) => nameOf(r.deleted_by), width: 120, order: "text" },
    { id: "deleted", label: "Deleted", text: (r) => sayWhen(new Date(r.deleted_at)), cell: (r) => <When at={r.deleted_at} />, width: 112, order: "time" },
    { id: "left", label: "Time left", text: (r) => sayLeft(r.days_left), cell: (r) => <Left row={r} />, width: 110, order: "amount" },
    { id: "size", label: "Size", text: (r) => (r.kind === "collection" ? plural(r.assets ?? 0, "asset") : r.size_bytes === undefined ? "None" : formatBytes(r.size_bytes)), width: 90, order: "amount", number: true },
  ];
}

/** What came of the last thing that was done here. */
interface Outcome {
  tone?: "warn" | "error";
  title: string;
  text?: ReactNode;
  /** The one thing that came back, to open. */
  back?: TrashRow;
}

const reasonsOf = (rows: TrashRow[], skipped: { id: string; reason: string }[]) => (
  <ul>{skipped.slice(0, 5).map((s) => <li key={s.id}>{quoted(rows.find((r) => trashId(r) === s.id)?.name ?? "An item")}: {s.reason}</li>)}{skipped.length > 5 && <li>And {plural(skipped.length - 5, "more", "more")}</li>}</ul>
);

/** Brings things back or removes them for good, and keeps what came of it. */
function useTrashWork(onDone: (gone: string[]) => void) {
  const qc = useQueryClient();
  const change = useChangeTrash();
  const [outcome, setOutcome] = useState<Outcome | null>(null);
  const restore = (rows: TrashRow[]) => {
    setOutcome(null);
    change.mutate({ action: "restore", ids: rows.map(trashId) }, {
      onError: (e) => setOutcome({ tone: "error", title: "Nothing was restored.", text: e.message }),
      onSuccess: ({ applied, skipped }) => {
        const back = rows.filter((r) => applied.includes(trashId(r)));
        onDone(applied);
        if (back.length) toastWithUndo(`${itemsNamed(back)} restored`, () => trashAgain(back), () => againTrash(qc), "Back in Trash");
        const [one] = back;
        if (skipped.length) setOutcome({ tone: back.length ? "warn" : "error", title: `${back.length ? `${itemsNamed(back)} ${back.length === 1 ? "was" : "were"} restored. ` : ""}${plural(skipped.length, "item was", "items were")} not restored.`, text: reasonsOf(rows, skipped) });
        else if (back.length === 1) setOutcome({ title: `${quoted(one!.name)} was restored to ${KINDS[one!.kind].back}.`, text: "Everyone who had access before has access again.", back: one });
        else setOutcome({ title: `${plural(back.length, "item was", "items were")} restored.`, text: "Everyone who had access before has access again." });
      },
    });
  };
  /** Refused with a sentence when nothing could be deleted, so that the question stays open. */
  const purge = async (rows: TrashRow[]) => {
    setOutcome(null);
    const { applied, skipped } = await change.mutateAsync({ action: "purge", ids: rows.map(trashId) });
    if (applied.length === 0) throw new Error(`Nothing was deleted: ${skipped[0]?.reason ?? "it is not in Trash any more"}.`);
    const gone = rows.filter((r) => applied.includes(trashId(r)));
    onDone(applied);
    toast({ text: `${itemsNamed(gone)} permanently deleted` });
    if (skipped.length) setOutcome({ tone: "warn", title: `${plural(applied.length, "item")} permanently deleted. ${plural(skipped.length, "was", "were")} not.`, text: reasonsOf(rows, skipped) });
  };
  return { restore, purge, busy: change.isPending, outcome, setOutcome };
}

function Purge({ rows, everyone, onClose, onPurge }: { rows: TrashRow[]; everyone: boolean; onClose: () => void; onPurge: (rows: TrashRow[]) => Promise<void> }) {
  const one = rows.length === 1 ? rows[0]! : null;
  return (
    <ConfirmDialog
      open
      destructive
      onOpenChange={onClose}
      title={one ? `Permanently delete ${nameInTitle(one.name, KINDS[one.kind].word.toLowerCase())}?` : `Permanently delete ${plural(rows.length, "item")}?`}
      name={one?.name}
      description={(
        <div className="grid gap-2">
          {everyone && <p><b>{one ? `It belongs to ${one.owner_email ? sayPerson("", one.owner_email) : "nobody"}.` : "Some of them may belong to other people."}</b></p>}
          {whatIsLost(rows).map((text) => <p key={text}>{text}</p>)}
          <p>This cannot be undone.</p>
        </div>
      )}
      confirmLabel="Delete permanently"
      cancelLabel={one ? "Keep it" : "Keep them"}
      busyLabel="Deleting…"
      onConfirm={async () => { await onPurge(rows); onClose(); }}
    />
  );
}

/** Asks before everything the reader has in Trash is removed, also what the list does not show now. */
function Empty({ total, hidden, onClose, onOutcome }: { total: number; hidden: number; onClose: () => void; onOutcome: (outcome: Outcome) => void }) {
  const [left, setLeft] = useState(0);
  const empty = useEmptyTrash(setLeft);
  const run = async () => {
    const { removed, skipped } = await empty.mutateAsync();
    if (skipped.length) onOutcome({ tone: "warn", title: `${plural(removed, "item")} permanently deleted. ${plural(skipped.length, "was", "were")} not.`, text: skipped[0]!.reason });
    else toast({ text: `${plural(removed, "item")} permanently deleted` });
    onClose();
  };
  return (
    <ConfirmDialog
      open
      destructive
      onOpenChange={onClose}
      title={total === 1 ? "Permanently delete the only item in Trash?" : `Permanently delete all ${sayCount(total)} items in Trash?`}
      description={(
        <div className="grid gap-2">
          {hidden > 0 && <p><b>{plural(hidden, "item is", "items are")} not in the list now because of your search or filters.</b> {hidden === 1 ? "It is" : "They are"} deleted too.</p>}
          <p>Their versions, comments and share links are deleted too, and links to them stay broken.</p>
          <p>The assets of deleted collections stay in Assets.</p>
          <p>This cannot be undone.</p>
        </div>
      )}
      confirmLabel="Delete permanently"
      cancelLabel="Keep them"
      busyLabel={left ? `Deleting, ${sayCount(left)} left…` : "Deleting…"}
      onConfirm={run}
    />
  );
}

function filtersOf(choices: (filter: string, name?: (value: string) => string | undefined) => ListFilter["options"], everyone: boolean): ListFilter[] {
  return [
    { id: "kind", label: "Kind", options: choices("kind", (v) => KINDS[v as TrashKind]?.word) },
    ...(everyone ? [{ id: "owner", label: "Owner", options: choices("owner") }] : []),
    { id: "deleted_by", label: "Deleted by", options: choices("deleted_by") },
    { id: "left", label: "7 days or less left", kind: "only", options: choices("left") },
  ];
}

const search = (state: ListState) => state.q !== "" || Object.values(state.filters).some((v) => v.length > 0);

const NO_RESTORE = "Only its owner or an administrator can restore it.";
const NO_PURGE = "Only its owner or an administrator can delete it.";

/** What can be done with one thing in Trash. */
function doneWith(r: TrashRow, { onLook, onRestore, onPurge }: { onLook: () => void; onRestore: () => void; onPurge: () => void }): Pick<ListRow, "direct" | "actions" | "destructive"> {
  const back = { label: "Restore", icon: RotateCcw, reason: r.may_restore ? undefined : NO_RESTORE, onSelect: onRestore };
  return {
    direct: { id: "restore", ...back },
    actions: [[{ id: "look", label: "Preview", icon: Eye, onSelect: onLook }, { id: "back", ...back }]],
    destructive: [{ id: "purge", label: "Delete permanently…", icon: Trash2, reason: r.may_restore ? undefined : NO_PURGE, onSelect: onPurge }],
  };
}

const sayKept = (days?: number) => (days === undefined ? undefined : `Deleted assets, collections, views and files are kept for ${plural(days, "day")}, then permanently deleted.`);
const sayEmpty = (days?: number) => `Deleted assets, collections, views and files appear here.${days === undefined ? "" : ` You can restore them for ${plural(days, "day")}.`}`;

interface AskingProps {
  about: TrashRow[] | "all";
  everyone: boolean;
  /** How many the reader has in Trash, and how many the list shows. */
  all: number;
  shown: number;
  work: ReturnType<typeof useTrashWork>;
  onClose: () => void;
}

/** The question before things are deleted for good. */
function Asking({ about, everyone, all, shown, work, onClose }: AskingProps) {
  if (about === "all") return <Empty total={all} hidden={all - shown} onClose={onClose} onOutcome={work.setOutcome} />;
  return <Purge rows={about} everyone={everyone} onClose={onClose} onPurge={work.purge} />;
}

/** How many things are in it, whatever the list is narrowed to, and for how long they stay. */
const inTrash = (data: ReturnType<typeof useTrashList>["query"]["data"]) => ({ all: data?.all ?? 0, days: data?.retention_days });

/** What was deleted: to bring back, or to remove for good (#3357). */
export function TrashPage({ currentPath, onNavigate }: PageProps) {
  const [state, onState, open] = useListAddress(currentPath, onNavigate);
  const whose = useEveryone(currentPath, onNavigate);
  const { everyone } = whose;
  const list = useTrashList(state, everyone);
  const chosen = useSelection(list.rows, trashId);
  const work = useTrashWork((gone) => chosen.drop(gone));
  const [asking, setAsking] = useState<TrashRow[] | "all" | null>(null);
  const columns = useMemo(() => columnsOf(list.nameOf, everyone), [list.nameOf, everyone]);
  const { all, days } = inTrash(list.query.data);
  const looked = list.rows.find((r) => trashId(r) === open.id);
  const places = { ...list, rows: list.rows.map((r) => ({ id: trashId(r) })) };
  const steps = useSteps({ open, list: places, state });
  const rowOf = (r: TrashRow): ListRow => ({
    id: trashId(r),
    name: r.name,
    href: open.href(trashId(r)),
    onOpen: () => open.onOpen(trashId(r)),
    line: [<span key="left"><Left row={r} /> left</span>, kindOf(r), <span key="at">Deleted <When at={r.deleted_at} />{r.deleted_by && ` by ${list.nameOf(r.deleted_by)}`}</span>],
    ...doneWith(r, { onLook: () => open.onOpen(trashId(r)), onRestore: () => work.restore([r]), onPurge: () => setAsking([r]) }),
  });
  return (
    <AssetsFrame tab="trash" about={sayKept(days)} onNavigate={onNavigate}>
      <ListPage
        {...list}
        title="Trash"
        within="bar"
        parts={whose.admin && <WhoseSwitch {...whose} onEveryone={(on) => { chosen.clear(); work.setOutcome(null); whose.onEveryone(on); }} />}
        nouns={ITEMS}
        icon={Trash2}
        state={state}
        onState={onState}
        ranked={false}
        wraps
        startSort={{ key: "deleted", dir: "desc" }}
        columns={columns}
        rowOf={rowOf}
        open={open.id}
        filters={filtersOf(list.choices, everyone)}
        tools={!everyone && all > 0 && <Button type="button" variant="outline" onClick={() => setAsking("all")}>Empty Trash…</Button>}
        searchLabel="Search Trash"
        selection={{
          ids: chosen.ids,
          onChange: chosen.onChange,
          max: MOST,
          running: work.busy ? "Working…" : undefined,
          actions: [[{ id: "restore", label: "Restore", icon: RotateCcw, onSelect: () => work.restore(chosen.items) }]],
          destructive: [{ id: "purge", label: "Delete permanently…", icon: Trash2, onSelect: () => setAsking(chosen.items) }],
        }}
        notes={work.outcome && <Came outcome={work.outcome} onHide={() => work.setOutcome(null)} onOpen={(r) => onNavigate(`${KINDS[r.kind].path}/${encodeURIComponent(r.id)}`)} />}
        emptyTitle="Trash is empty"
        empty={sayEmpty(days)}
      />
      {looked && <TrashLook row={looked} steps={steps} busy={work.busy} onRestore={() => { work.restore([looked]); open.onClose(); }} onClose={open.onClose} onAgain={list.onAgain} />}
      {asking && <Asking about={asking} everyone={everyone} all={all} shown={search(state) ? list.total : all} work={work} onClose={() => setAsking(null)} />}
    </AssetsFrame>
  );
}

function Came({ outcome: { tone, title, text, back }, onHide, onOpen }: { outcome: Outcome; onHide: () => void; onOpen: (row: TrashRow) => void }) {
  return (
    <Note tone={tone} title={title}>
      {text}
      <div className="flex flex-wrap gap-3">
        {back && <Button type="button" variant="link" className="px-0" onClick={() => onOpen(back)}>Open it</Button>}
        <Button type="button" variant="link" className="px-0" onClick={onHide}>Hide this</Button>
      </div>
    </Note>
  );
}
