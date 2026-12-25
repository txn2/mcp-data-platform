import { useRef, useState, type ReactNode } from "react";
import { ChevronDown, ChevronRight, CircleCheck } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";

import { toastWithUndo } from "@/api/changes";
import { againAssets, takeBack, useChangeAssets, type AssetBulk, type AssetBulkDone } from "@/api/portal/hooks/assetList";
import { againGroups, showGroupAgain, useDuplicateEffect, useDuplicateGroups, useNotDuplicates, type AssetGroup, type GroupMember, type GroupPage } from "@/api/portal/hooks/duplicateGroups";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Pager } from "@/components/patterns/Pager";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Loading, LoadingRows, NotLoaded, Note, Say } from "@/components/ui/say";
import { nameInTitle } from "@/lib/question";
import { plural, sayCount, sayDate } from "@/lib/values";
import { QuickLook } from "../list/QuickLook";
import { AssetsFrame, type Navigate, type PageProps } from "../parts/AssetsFrame";
import { nameOrCount, quoted } from "../parts/words";
import { CompareSheet } from "./CompareSheet";
import { DuplicateGroup } from "./DuplicateGroup";
import { inOrder } from "./groups";
import { useEveryone, WhoseSwitch } from "./whose";

type Way = "outdated" | "trash";

interface Open {
  digest: string;
  what: "compare" | "trash" | "look";
  id?: string;
}

const DID: Record<Way, { now: string; done: string }> = {
  outdated: { now: "Marking…", done: "marked as outdated" },
  trash: { now: "Moving…", done: "moved to Trash" },
};

function Skipped({ way, done, others }: { way: Way; done: AssetBulkDone; others: GroupMember[] }) {
  const first = done.skipped[0]!;
  const name = others.find((m) => m.id === first.asset_id)?.name ?? "One asset";
  return (
    <Note tone={done.applied.length ? "warn" : "error"} title={done.applied.length ? `${plural(done.applied.length, "asset")} ${DID[way].done}. ${plural(done.skipped.length, "was", "were")} not.` : "Nothing was changed."}>
      {quoted(name)}: {first.reason}{done.skipped.length > 1 && `, and ${sayCount(done.skipped.length - 1)} more`}.
    </Note>
  );
}

/** What the people who use the copies lose. */
function Lost({ kept, others }: { kept: GroupMember; others: GroupMember[] }) {
  const effect = useDuplicateEffect(kept.id, others.map((m) => m.id)).data;
  const it = others.length === 1 ? "it" : "one of them";
  return (
    <div className="grid gap-2">
      <p>{quoted(kept.name)}, changed {sayDate(new Date(kept.updated_at))}, is kept.</p>
      {effect?.everyone && <p><b>Everyone who signs in can open {it}, and not all of them can open the one you keep.</b></p>}
      {effect && !effect.everyone && effect.people > 0 && <p><b>{plural(effect.people, "person", "people")} can open {it} and cannot open the one you keep.</b></p>}
      {effect && effect.links > 0 && <p>{plural(effect.links, "link", "links")} from other items will stop working.</p>}
      <p>You can restore {others.length === 1 ? "it" : "them"} from Trash for 30 days.</p>
    </div>
  );
}

/** Asks before the other copies go to Trash, with what the people who use them lose. */
function TrashOthers({ kept, others, busy, error, onClose, onConfirm }: { kept: GroupMember; others: GroupMember[]; busy: boolean; error?: string; onClose: () => void; onConfirm: () => void }) {
  const [one] = others;
  const single = others.length === 1;
  return (
    <ConfirmDialog
      open
      destructive
      onOpenChange={onClose}
      title={single ? `Move ${nameInTitle(one!.name, "asset")} to Trash?` : `Move ${plural(others.length, "asset")} to Trash?`}
      name={single ? one!.name : undefined}
      description={<Lost kept={kept} others={others} />}
      confirmLabel="Move to Trash"
      cancelLabel={single ? "Keep it" : "Keep all"}
      busyLabel="Moving…"
      loading={busy}
      error={error}
      onConfirm={onConfirm}
    />
  );
}

/** What is done to the copies of a group, one group at a time. */
function useOthers(onGone: () => void) {
  const qc = useQueryClient();
  const change = useChangeAssets();
  const not = useNotDuplicates();
  const [running, setRunning] = useState<{ digest: string; way: Way } | null>(null);
  const [notes, setNotes] = useState<Record<string, ReactNode>>({});
  const say = (digest: string, note: ReactNode) => setNotes((all) => ({ ...all, [digest]: note }));
  const run = async (group: AssetGroup, kept: GroupMember, way: Way): Promise<void> => {
    const others = group.members.filter((m) => m.id !== kept.id);
    const does: AssetBulk = way === "trash" ? { action: "delete" } : { action: "set_status", status: "deprecated", replaced_by: kept.id };
    setRunning({ digest: group.digest, way });
    say(group.digest, null);
    try {
      const done = await change.mutateAsync({ ids: others.map((m) => m.id), change: does });
      const on = others.filter((m) => done.applied.includes(m.id));
      if (on.length) toastWithUndo(`${nameOrCount(on)} ${DID[way].done}`, takeBack(done, does), () => againAssets(qc));
      if (done.skipped.length) say(group.digest, <Skipped way={way} done={done} others={others} />);
      else onGone();
    } catch (e) {
      say(group.digest, <Note tone="error" title="Nothing was changed.">{(e as Error).message}. Try again.</Note>);
    } finally {
      setRunning(null);
    }
  };
  const dismiss = (digest: string) => not.mutate(digest, {
    onSuccess: () => {
      toastWithUndo("Group marked as not duplicates", () => showGroupAgain(digest), () => void againGroups(qc), "The group is in the list again");
      onGone();
    },
    onError: (e) => say(digest, <Note tone="error" title="Nothing was changed.">{e.message}. Try again.</Note>),
  });
  return { running, notes, run, dismiss };
}

/** The groups that were marked as not duplicates, and the way back for each. */
function Dismissed({ count, everyone }: { count: number; everyone: boolean }) {
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const read = useDuplicateGroups({ everyone, page: 1, dismissed: true, enabled: open });
  const [failed, setFailed] = useState("");
  if (count === 0) return null;
  const Icon = open ? ChevronDown : ChevronRight;
  const back = (digest: string) => showGroupAgain(digest).then(() => setFailed(""), (e: Error) => setFailed(e.message)).finally(() => void againGroups(qc));
  return (
    <section className="grid justify-items-start gap-1">
      <Button type="button" variant="link" className="px-0" aria-expanded={open} onClick={() => setOpen(!open)}><Icon aria-hidden />Marked as not duplicates ({sayCount(count)})</Button>
      {failed && <Note tone="error" title="The group was not shown again.">{failed}</Note>}
      {open && read.isError && <NotLoaded small what="These groups" onRetry={() => void read.refetch()} />}
      {open && read.isPending && <div className="w-full"><LoadingRows rows={2} /></div>}
      {open && read.data && (
        <ul className="w-full rounded-md border bg-card">
          {read.data.groups.map((g) => (
            <li key={g.digest} className="flex flex-wrap items-center gap-x-3 gap-y-1 border-t px-4 py-2 first:border-t-0">
              <span className="min-w-0 flex-1 wrap-anywhere"><b>{inOrder(g)[0]!.name}</b> <span className="text-muted-foreground">and {plural(g.members.length - 1, "other")}</span></span>
              <Button type="button" variant="outline" onClick={() => void back(g.digest)}>Show this group again</Button>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

function howMany({ total, members, assets, compared }: GroupPage, everyone: boolean): string {
  const found = total ? `${plural(total, "group")}, ${plural(members, "asset")}` : "";
  const part = compared < assets ? `Only ${sayCount(compared)} of ${everyone ? "the" : "your"} ${sayCount(assets)} assets could be compared so far.` : "";
  return [found, part].filter(Boolean).join(". ");
}

function None({ page }: { page: GroupPage }) {
  if (page.assets === 0) return <Say icon={CircleCheck} title="No assets yet">Assets that look alike appear here, once there are some to compare.</Say>;
  if (page.dismissed > 0) return <Say icon={CircleCheck} title="No groups left to check">You marked {plural(page.dismissed, "group")} as not duplicates.</Say>;
  return <Say icon={CircleCheck} title="No duplicates found">No two assets have nearly the same name, description and tags.</Say>;
}

/** Groups of assets that look alike: one is kept, the others are cleared away (#3356). */
export function DuplicatesPage({ currentPath, onNavigate }: PageProps) {
  const whose = useEveryone(currentPath, onNavigate);
  return (
    <AssetsFrame tab="duplicates" onNavigate={onNavigate}>
      {whose.admin && <div><WhoseSwitch {...whose} /></div>}
      <Groups key={String(whose.everyone)} everyone={whose.everyone} onNavigate={onNavigate} />
    </AssetsFrame>
  );
}

function Groups({ everyone, onNavigate }: { everyone: boolean; onNavigate: Navigate }) {
  const [page, setPage] = useState(1);
  const read = useDuplicateGroups({ everyone, page });
  const [keep, setKeep] = useState<Record<string, string>>({});
  const [open, setOpen] = useState<Open | null>(null);
  const said = useRef<HTMLParagraphElement>(null);
  // A group that is dealt with leaves, and the cursor with it.
  const others = useOthers(() => said.current?.focus());
  const { data } = read;
  if (!data) return <Comparing everyone={everyone} failed={read.isError} onAgain={() => void read.refetch()} />;
  const keptOf = (g: AssetGroup) => g.members.find((m) => m.id === keep[g.digest]) ?? inOrder(g)[0]!;
  const now = open && data.groups.find((g) => g.digest === open.digest);
  const go = (to: number) => { setPage(to); said.current?.focus(); };
  const trash = async (g: AssetGroup) => { await others.run(g, keptOf(g), "trash"); setOpen(null); };
  const close = () => setOpen(null);
  const windowOf = (g: AssetGroup, { what, id }: Open) => {
    const kept = keptOf(g);
    if (what === "compare") return <CompareSheet members={inOrder(g)} keep={kept.id} onKeep={(to) => setKeep({ ...keep, [g.digest]: to })} onClose={close} />;
    if (what === "trash") return <TrashOthers kept={kept} others={g.members.filter((m) => m.id !== kept.id)} busy={others.running !== null} onClose={close} onConfirm={() => trash(g)} />;
    return <Look members={inOrder(g)} id={id!} onLook={(to) => setOpen({ digest: g.digest, what, id: to })} onClose={close} onAgain={() => void read.refetch()} onNavigate={onNavigate} />;
  };
  return (
    <>
      <p ref={said} role="status" tabIndex={-1} className="text-muted-foreground outline-none empty:hidden">{howMany(data, everyone)}</p>
      {data.groups.length === 0 && <Card className="px-4"><None page={data} /></Card>}
      {data.groups.map((g) => {
        const way = others.running?.digest === g.digest ? others.running.way : undefined;
        return (
          <DuplicateGroup
            key={g.digest}
            group={g}
            keep={keptOf(g).id}
            owner={everyone}
            running={way && { [way]: DID[way].now }}
            note={others.notes[g.digest]}
            onKeep={(id) => setKeep({ ...keep, [g.digest]: id })}
            onLook={(id) => setOpen({ digest: g.digest, what: "look", id })}
            onCompare={() => setOpen({ digest: g.digest, what: "compare" })}
            onNot={() => others.dismiss(g.digest)}
            onOutdated={() => void others.run(g, keptOf(g), "outdated")}
            onTrash={() => setOpen({ digest: g.digest, what: "trash" })}
          />
        );
      })}
      {data.total > data.per_page && <Pager label="Pages of groups" page={page} perPage={data.per_page} total={data.total} failed={read.isError} onPage={go} />}
      <Dismissed count={data.dismissed} everyone={everyone} />
      {now && windowOf(now, open)}
    </>
  );
}

function Comparing({ everyone, failed, onAgain }: { everyone: boolean; failed: boolean; onAgain: () => void }) {
  if (failed) return <Card className="px-4"><NotLoaded what={everyone ? "The assets" : "Your assets"} onRetry={onAgain} /></Card>;
  return (
    <div className="grid gap-3">
      <p className="text-muted-foreground">Comparing {everyone ? "the" : "your"} assets. This can take up to a minute.</p>
      <Card className="px-4"><Loading label="Comparing the assets" usual="With many assets it can take a minute." /></Card>
    </div>
  );
}

/** A quick look at one of a group, and the way to the others of it. */
function Look({ members, id, onLook, onClose, onAgain, onNavigate }: { members: GroupMember[]; id: string; onLook: (id: string) => void; onClose: () => void; onAgain: () => void; onNavigate: Navigate }) {
  const at = members.findIndex((m) => m.id === id);
  return <QuickLook id={id} settled steps={{ at, total: members.length, onStep: (by) => onLook(members[at + by]!.id) }} onClose={onClose} onAgain={onAgain} onOpen={() => onNavigate(`/assets/${encodeURIComponent(id)}`)} />;
}
