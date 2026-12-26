import { useState, type ReactNode } from "react";
import { CircleCheck, Download, FolderOpen, FolderPlus, Share2, Tag, Trash2, TriangleAlert, X } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";

import { authHeaders } from "@/api/portal/client";
import { againAssets, allThatMatch, useAssetPlace, useStarAsset, type AssetListPath, type AssetRow } from "@/api/portal/hooks/assetList";
import { useSteps } from "@/api/list";
import { contentUrlOf } from "@/components/AssetPreviewBody";
import { useStandaloneDownload } from "@/components/StandaloneDownload";
import type { Action } from "@/components/ui/action-menu";
import type { ListRow, ListSelection } from "@/components/ui/list";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import type { ListState } from "@/lib/list";
import { toast } from "@/lib/toast";
import type { OpenRow } from "@/lib/useListAddress";
import { useSelection } from "@/lib/useSelection";
import { useAuthStore } from "@/stores/auth";
import type { Navigate } from "../parts/AssetsFrame";
import { AssetThumb } from "../parts/AssetThumb";
import { kindWord, Signs, statusWord } from "../parts/words";
import { PartlyDone } from "../parts/PartlyDone";
import { AssetWindow } from "./AssetWindows";
import type { NameOf } from "./columns";
import { ASSETS, mayGive, type AssetDoing } from "./doing";
import type { Partly } from "./partly";
import { QuickLook } from "./QuickLook";

const MOST = 500;

interface Listed {
  rows: AssetRow[];
  total: number;
  perPage?: number;
  load?: string;
  nameOf: NameOf;
  onAgain: () => void;
}

interface Options {
  list: Listed;
  state: ListState;
  open: OpenRow;
  path: AssetListPath;
  /** Where a row leads: the asset's page, with the list it came from. */
  toAsset: (asset: AssetRow) => string;
  /** The reader looks at everybody's assets. */
  admin?: boolean;
  /** The list is there to tidy: what is offered first is to mark as outdated. */
  tidies?: boolean;
  /** What else an administrator can do with them. */
  more?: (items: AssetRow[]) => Action[];
  /** What a phone says under a name, where that is not the status, kind, date and owner. */
  factsOf?: (asset: AssetRow) => ReactNode[];
  onNavigate: Navigate;
}

/** `shares`: the reader's persona lets them share. */
type Who = Pick<Options, "admin" | "tidies" | "more"> & { shares: boolean };
type Do = (what: AssetDoing["what"], items: AssetRow[]) => void;

type Act = (id: AssetDoing["what"], label: string, icon: Action["icon"]) => Action;

/** What may be changed about it by whoever can edit it. */
function changesOf(a: AssetRow, act: Act, tidies?: boolean): Action[] {
  const outdated = { ...act("outdated", "Mark as outdated…", TriangleAlert), reason: a.status?.value === "deprecated" ? "Already marked as outdated" : undefined };
  return [...(tidies ? [outdated] : []), act("status", "Set status…", CircleCheck), act("tags", "Add tags…", Tag), ...(a.tags.length ? [act("untag", "Remove tags…", X)] : [])];
}

/** What can be done with one asset. What its reader may not do is not offered. */
function actionsOf(a: AssetRow, { admin, tidies, more, shares }: Who, onDo: Do, onDownload: () => void): Pick<ListRow, "actions" | "destructive"> {
  const act: Act = (id, label, icon) => ({ id, label, icon, onSelect: () => onDo(id, [a]) });
  const change = a.may_change ? changesOf(a, act, tidies) : [];
  const give = mayGive(a, admin);
  return {
    actions: [
      [{ id: "download", label: "Download", icon: Download, onSelect: onDownload }],
      ...(more ? [more([a])] : []),
      change,
      [...(more ? [] : [act("collection", "Add to collection…", FolderOpen), act("project", "Add to project…", FolderPlus)]), ...(give && shares ? [act("share", "Share…", Share2)] : [])],
    ],
    destructive: give ? [act("trash", "Move to Trash…", Trash2)] : [],
  };
}

export const StatusOf = ({ asset }: { asset: AssetRow }) => (asset.status ? <Status word={statusWord(asset.status.value)} /> : null);

function lineOf(a: AssetRow, nameOf: NameOf): ReactNode[] {
  return [
    ...(a.status ? [<StatusOf key="status" asset={a} />] : []),
    kindWord(a.kind_label),
    <When key="at" at={a.updated_at} />,
    a.mine ? "You" : nameOf(a.owner_email),
  ];
}

/** Everything that is chosen, and what can be done with all of it. */
function chosenActions(items: AssetRow[], { admin, tidies, more, shares }: Who, onDo: Do): Pick<ListSelection, "actions" | "destructive"> {
  const act = (id: AssetDoing["what"], label: string, icon: Action["icon"], reason?: string | false): Action => ({ id, label, icon, reason: reason || undefined, onSelect: () => onDo(id, items) });
  const change = items.some((a) => a.may_change);
  const give = items.some((a) => mayGive(a, admin));
  const tagged = items.some((a) => a.may_change && a.tags.length > 0);
  const viewOnly = !change && "You have view-only access";
  const owners = !give && "Only the owner can do this";
  const [tags, collection, status] = [act("tags", "Add tags…", Tag, viewOnly), act("collection", "Add to collection…", FolderOpen), act("status", "Set status…", CircleCheck, viewOnly)];
  if (more) {
    const share = shares ? [act("share", "Share…", Share2, owners)] : [];
    return { actions: [[...more(items), status, tags], [...share, act("untag", "Remove tags…", X, !tagged && "The selected assets have no tags")]], destructive: [act("trash", "Move to Trash…", Trash2, owners)] };
  }
  return {
    actions: [
      ...(tidies ? [[act("outdated", "Mark as outdated…", TriangleAlert, viewOnly), collection], [status, tags]] : [[tags, collection, status]]),
      [act("untag", "Remove tags…", X, viewOnly || (!tagged && "The selected assets have no tags")), act("project", "Add to project…", FolderPlus), ...(shares ? [act("share", "Share…", Share2, owners)] : [])],
    ],
    destructive: [act("trash", "Move to Trash…", Trash2, owners)],
  };
}

/**
 * The rows of a list of assets and all that is done from them: opening, a quick
 * look, stars, changing one or many. The windows that this opens are `windows`.
 */
export function useAssetRows({ list, state, open, path, toAsset, admin, tidies, more, factsOf, onNavigate }: Options) {
  const qc = useQueryClient();
  const star = useStarAsset();
  const who: Who = { admin, tidies, more, shares: useAuthStore((s) => s.canShare()) };
  const chosen = useSelection(list.rows, (a) => a.id);
  const [only, setOnly] = useState(false);
  const [doing, setDoing] = useState<AssetDoing | null>(null);
  const [left, setLeft] = useState<Partly<AssetRow> | null>(null);
  const download = useStandaloneDownload(authHeaders);
  const onDo: Do = (what, items) => setDoing({ what, items });
  const showsOnly = only && chosen.items.length > 0;
  const rows = showsOnly ? chosen.items : list.rows;

  const onStar = (a: AssetRow) => star.mutate({ id: a.id, on: !a.starred }, { onError: (e) => toast({ text: `Your favorites could not be updated. ${e.message}` }) });
  const rowOf = (a: AssetRow): ListRow => ({
    id: a.id,
    name: a.name,
    href: inBase(toAsset(a)),
    onOpen: () => onNavigate(toAsset(a)),
    after: <Signs asset={a} />,
    line: factsOf?.(a) ?? lineOf(a, list.nameOf),
    ...(!more && { starred: a.starred, onStar: () => onStar(a) }),
    onPreview: () => open.onOpen(a.id),
    ...actionsOf(a, who, onDo, () => void download.start(contentUrlOf(a.id), a.name, a.content_type)),
    picture: <AssetThumb asset={a} />,
    card: {
      line: `${kindWord(a.kind_label)} · ${a.mine ? "You" : list.nameOf(a.owner_email)}`,
      foot: <><StatusOf asset={a} /><When at={a.updated_at} /></>,
    },
  });

  const selection: ListSelection = {
    ids: chosen.ids,
    onChange: (ids) => { chosen.onChange(ids); if (ids.size === 0) setOnly(false); },
    max: MOST,
    ...chosenActions(chosen.items, who, onDo),
    only: showsOnly,
    onOnly: setOnly,
    onAll: list.total <= MOST ? () => { allThatMatch(state, path, list.total).then((all) => chosen.onItems(all), (e: Error) => toast({ text: `Not all assets could be selected. ${e.message}` })); } : undefined,
  };

  const away = chosen.items.filter((a) => !list.rows.some((r) => r.id === a.id)).length;
  const done = ({ what }: AssetDoing, applied: string[], part: Partly<AssetRow> | null) => {
    if (what === "trash") chosen.drop(applied);
    setDoing(null);
    setLeft(part);
  };
  const show = (assets: AssetRow[]) => {
    chosen.onItems(assets);
    setOnly(true);
    setLeft(null);
  };
  const windows = (
    <>
      {open.id && <Look id={open.id} {...{ list, state, open, path, onNavigate, toAsset }} />}
      {doing && <AssetWindow doing={doing} admin={admin} away={doing.items.length > 1 ? away : 0} onClose={() => { setDoing(null); againAssets(qc); }} onDone={done} onNavigate={onNavigate} />}
      {download.dialog}
    </>
  );
  return {
    rows,
    total: showsOnly ? rows.length : list.total,
    rowOf,
    selection,
    windows,
    onDo,
    left: left && <PartlyDone left={left} nouns={ASSETS} onShow={show} onHide={() => setLeft(null)} />,
  };
}

/** The quick look, with its place in the list it was opened from. */
function Look({ id, list, state, open, path, toAsset, onNavigate }: { id: string } & Omit<Options, "admin" | "tidies" | "more" | "factsOf">) {
  const settled = !list.load;
  const row = list.rows.find((a) => a.id === id);
  const place = useAssetPlace(id, settled ? state : null, path);
  const steps = useSteps({ open, list, state }, place.data);
  return <QuickLook id={id} row={row} settled={settled} steps={steps} onClose={open.onClose} onOpen={() => onNavigate(row ? toAsset(row) : `/assets/${encodeURIComponent(id)}`)} onAgain={list.onAgain} />;
}
