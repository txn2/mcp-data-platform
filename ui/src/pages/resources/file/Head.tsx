import { Download, FolderInput, FolderKanban, Link, Pencil, Share2, SquareDashed, SquareTerminal, Table, Trash2, Upload } from "lucide-react";

import { useName } from "@/api/portal/hooks/names";
import { useTablePlaces } from "@/api/tables/make";
import { isRegistrableType } from "@/api/tables/types";
import { HeadLabel } from "@/components/reading/ReadingHead";
import type { DocAction } from "@/components/renderers/docActions";
import { whyNotEdited } from "@/components/renderers/registry";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { When } from "@/components/ui/values";
import type { Crumb } from "@/components/patterns/PageHeader";
import { copyLink, copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { useAuthStore } from "@/stores/auth";
import type { Navigate } from "@/pages/assets/parts/AssetsFrame";
import { placeHref } from "../files/place";
import { crumbsOf } from "../files/where";
import type { FileThing } from "./thing";

export type FileDoingHere = "edit" | "kind" | "version" | "move" | "table" | "share" | "project" | "trash";

/** The library and the folders it is in. Whoever has it only by a share is not told its folder. */
export function crumbsOfFile({ base, place, where, shared }: FileThing, onNavigate: Navigate): Crumb[] {
  const home = { base };
  const to = (name: string, href: string): Crumb => ({ label: name, onOpen: () => onNavigate(href) });
  if (shared) return [to("Resources", placeHref({ library: "", path: "" }, home)), to("Shared with me", placeHref({ library: "shared", path: "" }, home))];
  const { above, here } = crumbsOf(where, home, (p) => placeHref(p, home));
  return [...above.map((c) => to(c.name, c.href)), to(here, placeHref(place, home))];
}

/** Which version it is, who made it and when. */
export function Line({ thing: { file, versions, current } }: { thing: FileThing }) {
  const me = useAuthStore((s) => s.user?.email);
  const by = versions?.find((v) => v.version === current)?.created_by;
  const name = useName(by) || by;
  return (
    <>
      {current !== undefined && <span>Version {current}</span>}
      <span>{by ? <>{by === me ? "You" : <bdi>{name}</bdi>} changed this file</> : "Changed"} <When at={file.updated_at} /></span>
    </>
  );
}

interface ActionsProps {
  thing: FileThing;
  /** The earlier version that is shown. */
  old?: number;
  busy: boolean;
  onDownload: () => void;
  onDo: (what: FileDoingHere) => void;
}

export function Actions({ thing, old, busy, onDownload, onDo }: ActionsProps) {
  return (
    <>
      {thing.shares && <Button type="button" variant="outline" onClick={() => onDo("share")}><Share2 aria-hidden /><HeadLabel>Share</HeadLabel></Button>}
      <Button type="button" variant="outline" busy={busy && "Preparing…"} onClick={onDownload}><Download aria-hidden /><HeadLabel>{old ? `Download version ${old}` : "Download"}</HeadLabel></Button>
    </>
  );
}

const line = (id: string, label: string, icon: Action["icon"], onSelect: () => void, hint?: string): Action => ({ id, label, icon, onSelect, hint });

/** Whether a table can be made from it, in some connection. */
export function useMayMakeTable({ file, can }: Pick<FileThing, "file" | "can">): boolean {
  const fits = can && isRegistrableType(file.mime_type, file.filename);
  return Boolean(useTablePlaces(fits).data?.some((p) => !p.reason)) && fits;
}

/** Everything else, in the order of how often it is needed. */
export function Menu({ thing, docActions, onText, onDo }: { thing: FileThing; docActions: DocAction[]; /** Left out where there is no text to change. */ onText?: () => void; onDo: (what: FileDoingHere) => void }) {
  const { file, can, boss, removes, admin, base, id } = thing;
  const tables = useMayMakeTable(thing);
  const changes = [
    ...(can ? [line("edit", "Name, description, tags…", Pencil, () => onDo("edit"))] : []),
    ...(onText ? [{ ...line("text", "Edit text", SquareTerminal, onText), reason: whyNotEdited(file.size_bytes) }] : []),
    ...(can ? [line("version", "New version…", Upload, () => onDo("version"), "Replace this file")] : []),
    ...(boss ? [line("move", "Move to…", FolderInput, () => onDo("move"))] : []),
    ...(tables ? [line("table", "Create table…", Table, () => onDo("table"), "Query the data with SQL")] : []),
  ];
  const document = docActions.map((a) => ({ id: a.id, label: a.label, icon: a.icon ?? SquareDashed, onSelect: a.onSelect, reason: a.disabled ? "The file is being prepared." : undefined }));
  const others = [
    ...(admin ? [] : [line("project", "Add to project…", FolderKanban, () => onDo("project"))]),
    line("link", "Copy link", Link, () => copyLink(inBase(`${base}/${encodeURIComponent(id)}`))),
    ...(file.uri ? [line("address", "Copy reference", Link, () => copyText(file.uri, "The reference"))] : []),
  ];
  return <ActionMenu label="More actions" groups={[document, changes, others].filter((g) => g.length > 0)} destructive={removes ? [line("trash", "Delete…", Trash2, () => onDo("trash"))] : []} />;
}
