import { useState } from "react";
import { Copy, FileText, LayoutGrid, Plus, Trash2 } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";

import { findAssets } from "@/api/portal/hooks/assetList";
import { useAddAssetRef, useAssetRefs, useRemoveAssetRef, type AssetRef, type AssetRefsResponse } from "@/api/portal/hooks/assetRefs";
import { findFiles } from "@/api/portal/hooks/resourceList";
import { useItemUses } from "@/api/portal/hooks/whoCanOpen";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { FactCard } from "@/components/reading/FactCard";
import { Few } from "@/components/reading/Few";
import { ProducersCard } from "@/components/reading/ProducersCard";
import { UsedByCard } from "@/components/reading/UsedByCard";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { SegmentField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { LoadingRows, NotLoaded, Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { ItemLink } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import type { PickSource } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { useSending } from "@/lib/useSending";
import { plural } from "@/lib/values";
import type { Navigate } from "../parts/AssetsFrame";
import { KIND_WORD, quoted } from "../parts/words";
import type { AssetThing } from "./thing";

type Props = { thing: AssetThing; onNavigate: Navigate };

/** What the asset is made of, what uses it, and who makes it. */
export function LinksTab({ thing, onNavigate }: Props) {
  const { id, pinned } = thing;
  const uses = useItemUses("assets", id);
  return (
    <>
      <Uses thing={thing} onNavigate={onNavigate} />
      <UsedByCard noun="asset" read={uses} about={pinned ? `Readers of these items continue to see version ${pinned}.` : "New versions appear in these items immediately."} onNavigate={onNavigate} />
      <ProducersCard kind="asset" id={thing.id} noun="asset" mine={thing.mine} owner={thing.asset.owner_email} admin={thing.admin} madeAt={thing.asset.created_at} onNavigate={onNavigate} />
    </>
  );
}

const placeOf = ({ target_kind: kind, target_id: id }: AssetRef) => `/${kind === "asset" ? "assets" : "resources"}/${encodeURIComponent(id)}`;
const nameOf = (r: AssetRef) => r.display_name || r.filename || "An item without a name";

/** What to know before adding: said only when others can open the asset. */
const noticeOf = ({ audience, notice }: AssetRefsResponse) => (audience.public || audience.shared_with_users ? notice : "");

function Uses({ thing: { id }, onNavigate }: Props) {
  const read = useAssetRefs(id);
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<AssetRef | null>(null);
  const answer = read.data;
  if (!answer) return <FactCard title="Uses">{read.isError ? <NotLoaded small what="What this asset uses" onRetry={() => void read.refetch()} /> : <LoadingRows rows={2} />}</FactCard>;
  // What its page asks for while it is open is shown with the data.
  const items = answer.data.filter((r) => r.target_kind === "asset" || r.target_kind === "resource");
  const full = answer.total >= answer.max;
  return (
    <FactCard title="Uses" count={items.length} action={answer.can_edit && <Button type="button" variant="link" className="px-1" reason={full && `An asset can use up to ${answer.max} items.`} onClick={() => setAdding(true)}><Plus aria-hidden />Add…</Button>}>
      {items.length === 0 && <p className="text-muted-foreground">This asset does not use other assets or resources.</p>}
      <Few of={items} keyOf={(r) => `${r.target_kind} ${r.target_id}`} label="Uses">
        {(r) => <OneUse item={r} can={answer.can_edit} onRemove={() => setRemoving(r)} onNavigate={onNavigate} />}
      </Few>
      {full && <p className="text-muted-foreground">This asset uses {answer.max} items, which is the limit.</p>}
      {adding && <AddItems id={id} held={answer.data} max={answer.max} notice={noticeOf(answer)} onClose={() => setAdding(false)} />}
      {removing && <RemoveItem id={id} item={removing} sure={answer.content_scanned} onClose={() => setRemoving(null)} />}
    </FactCard>
  );
}

function OneUse({ item, can, onRemove, onNavigate }: { item: AssetRef; can: boolean; onRemove: () => void; onNavigate: Navigate }) {
  const Icon = item.target_kind === "asset" ? LayoutGrid : FileText;
  const open = !item.broken && item.readable !== false;
  const what = item.target_kind === "asset" ? "Asset" : "Resource";
  const says = item.broken ? "Deleted. The asset shows an empty space here." : !open ? "You cannot open this item." : `${what}${item.occurrences?.length ? ", shown in the content" : ""}`;
  return (
    <div className="flex items-start gap-1 py-1.5">
      <div className="min-w-0 flex-1">
        {open ? <ItemLink icon={Icon} name={nameOf(item)} href={inBase(placeOf(item))} onOpen={() => onNavigate(placeOf(item))} /> : <span className="flex min-w-0 items-center gap-2"><Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" /><span className="wrap-anywhere">{nameOf(item)}</span></span>}
        <p className="pl-6 text-xs text-muted-foreground">{says}</p>
      </div>
      {can && (
        <ActionMenu
          label={`More for ${nameOf(item)}`}
          groups={[[{ id: "copy", label: "Copy the address for assistants", icon: Copy, onSelect: () => copyText(item.uri, "The address") }]]}
          destructive={[{ id: "remove", label: "Remove…", icon: Trash2, onSelect: onRemove }]}
        />
      )}
    </div>
  );
}

function RemoveItem({ id, item, sure, onClose }: { id: string; item: AssetRef; sure: boolean; onClose: () => void }) {
  const remove = useRemoveAssetRef(id);
  const add = useAddAssetRef(id);
  const target = { kind: item.target_kind, id: item.target_id };
  const shown = Boolean(item.occurrences?.length);
  const lines = (item.occurrences ?? []).slice(0, 3).map((o) => o.line);
  const run = () =>
    remove.mutate(target, {
      onSuccess: () => {
        toast({ text: `${quoted(nameOf(item))} removed`, undo: item.broken ? undefined : () => add.mutate(target, { onSuccess: () => toast({ text: "Undone" }), onError: (e) => toast({ text: `It could not be undone: ${e.message}` }) }) });
        onClose();
      },
    });
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      destructive
      title={`Remove ${quoted(nameOf(item))}?`}
      description={shown
        ? `The content of this asset shows this item in ${lines.length === 1 ? "line" : "lines"} ${lines.join(", ")}${item.occurrences!.length > 3 ? " and others" : ""}. After you remove it, the asset shows an empty space there.`
        : sure ? "The content of this asset does not show this item. The item itself is not deleted." : "It is not known whether the content of this asset shows this item. If it does, the asset shows an empty space there afterwards."}
      confirmLabel="Remove"
      cancelLabel="Keep it"
      busyLabel="Removing…"
      loading={remove.isPending}
      error={remove.error?.message}
      onConfirm={run}
    />
  );
}

const HELD = "Already added";
const files = (held: Set<string>): PickSource => ({
  word: ["resource", "resources"],
  placeholder: "Search resources",
  search: async (text, signal) => {
    const { items, total } = await findFiles(text, signal);
    return { total, items: items.map((f) => ({ id: f.id, name: f.name, icon: FileText, detail: [f.library_name, f.path].filter(Boolean).join(" / ") || undefined, reason: held.has(f.id) ? HELD : undefined })) };
  },
});
const assets = (held: Set<string>, own: string): PickSource => ({
  word: ["asset", "assets"],
  placeholder: "Search assets",
  search: async (text, signal) => {
    const { items, total } = await findAssets(text, signal);
    return { total, items: items.filter((a) => a.id !== own).map((a) => ({ id: a.id, name: a.name, icon: LayoutGrid, detail: KIND_WORD[a.kind] ?? a.kind_label, reason: held.has(a.id) ? HELD : undefined })) };
  },
});

function AddItems({ id, held, max, notice, onClose }: { id: string; held: AssetRef[]; max: number; notice: string; onClose: () => void }) {
  const add = useAddAssetRef(id);
  const qc = useQueryClient();
  const [kind, setKind] = useState<"resource" | "asset">("resource");
  const [chosen, setChosen] = useState<{ resource: string[]; asset: string[] }>({ resource: [], asset: [] });
  const [sources] = useState(() => {
    const has = new Set(held.map((r) => r.target_id));
    return { resource: files(has), asset: assets(has, id) };
  });
  const left = max - held.length;
  const n = chosen.resource.length + chosen.asset.length;
  const sending = useSending("Not everything was added");
  const send = () =>
    sending.run(async () => {
      // One after another: each is put after the one before it.
      for (const kindOf of ["resource", "asset"] as const) {
        for (const target of chosen[kindOf]) {
          await add.mutateAsync({ kind: kindOf, id: target });
          setChosen((c) => ({ ...c, [kindOf]: c[kindOf].filter((x) => x !== target) }));
        }
      }
    }, {
      onDone: () => {
        toast({ text: `${plural(n, "item")} added` });
        void qc.invalidateQueries({ queryKey: ["uses"] });
        onClose();
      },
    });
  return (
    <Sheet
      open
      title="Add assets or resources"
      dirty={n > 0}
      busy={sending.busy}
      onClose={onClose}
      onSubmit={send}
      failure={sending.failure}
      footer={<><Button type="button" variant="outline" disabled={sending.busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={sending.busy && "Adding…"} reason={n === 0 && "Choose what to add."}>{n ? `Add ${plural(n, "item")}` : "Add"}</Button></>}
    >
      <p className="text-muted-foreground">The content of this asset can then show them. Copy the address of an item from its menu and put it in the content.</p>
      <SegmentField required label="Add" value={kind} onChange={setKind} options={[{ value: "resource", label: "Resources" }, { value: "asset", label: "Assets" }]} />
      <PickManyField
        key={kind}
        label={kind === "resource" ? "Resources" : "Assets"}
        help={`You can add ${plural(left, "more item")}.`}
        source={sources[kind]}
        max={left - (n - chosen[kind].length)}
        value={chosen[kind]}
        onChange={(v) => setChosen((c) => ({ ...c, [kind]: v }))}
      />
      {notice && <Note tone="warn" title="Others will see what you add.">{notice}</Note>}
    </Sheet>
  );
}
