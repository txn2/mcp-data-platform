import { useRef, useState, type ReactNode } from "react";
import { CircleCheck, ExternalLink, X } from "lucide-react";

import { useSiteRefresh } from "@/api/sites/base";
import { useFileUses, type FileText } from "@/api/sites/files";
import { DEV, environmentAfter, environmentOf, mayChange, type Site, type SiteFacts } from "@/api/sites/site";
import { TEXT_INLINE_LIMIT } from "@/components/renderers/registry";
import type { SourceEditorHandle } from "@/components/SourceEditor";
import { Button, IconButton } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { externalLinkProps } from "@/lib/assetLinks";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { toast } from "@/lib/toast";
import { plural, sayCount } from "@/lib/values";
import { addressPath, isPageFile, kindOf } from "../files/kinds";
import { useSiteDialog } from "../frame/dialogs";
import { bareAddress, lineOf, toFile, type Navigate } from "../words";
import { FileFrame, useFileMenu } from "./FileFrame";
import { SaveSheet } from "./SaveSheet";
import { Questions, Troubles, type Window } from "./Troubles";
import { UsesSheet } from "./UsesSheet";
import { useTextOfFile, type TextOfFile } from "./useTextOfFile";
import { Workspace } from "./Workspace";

const FIRST_SAVE = "Save or discard your changes first.";

interface TextPageProps {
  site: Site;
  facts?: SiteFacts;
  path: string;
  fresh: boolean;
  text: FileText | null;
  size: number;
  type: string;
  location: string;
  onNavigate: Navigate;
}
/** Nobody else changed it, and it can still be saved. */
const isFree = ({ trouble }: TextOfFile) => trouble === null || trouble.is === "deleted";

/** The text of a file, the page it makes beside it, and Save. */
export function TextPage({ site, path, text, size, type, location, onNavigate }: TextPageProps) {
  const may = mayChange(site);
  const file = useTextOfFile(site.name, path, text, environmentOf(site, DEV)?.release ?? 0);
  const [open, setOpen] = useState<Window>("");
  const [large, setLarge] = useState(false);
  const editor = useRef<SourceEditorHandle>(null);
  const [wanted, setWanted] = useState(lineOf(location));
  const dirty = may && file.dirty;
  const { saved, setSaved, stored } = useStored({ site: site.name, path, isNew: text === null, dirty, onNavigate });
  const { menu, windows } = useFileMenu(site, { path, size, release: file.base, blocked: dirty ? FIRST_SAVE : undefined }, onNavigate);
  const can = dirty && isFree(file);
  const close = () => setOpen("");
  const save = () => {
    if (!can) return;
    const over = new Blob([file.text]).size > TEXT_INLINE_LIMIT;
    setLarge(over);
    if (!over) setOpen("save");
  };
  const typed = (next: string) => {
    setSaved(null);
    setLarge(false);
    file.setText(next);
  };
  return (
    <FileFrame site={site} path={path} about={<About site={site} path={path} file={file} onUses={() => setOpen("uses")} />} onNavigate={onNavigate} actions={may ? <Actions file={file} can={can} menu={menu} onSave={save} onDiscard={() => setOpen("discard")} /> : menu}>
      {!may && <p className="text-muted-foreground">{whyRead(site)}</p>}
      <TooLarge on={large} />
      <Troubles site={site} path={path} file={file} onOpen={setOpen} />
      <SavedNote site={site} path={path} release={saved} onHide={() => setSaved(null)} />
      <Workspace site={site.name} path={path} type={type} file={file} may={may} editor={editor} wanted={wanted} onWanted={setWanted} onType={typed} onSave={save} />
      {windows}
      {open === "save" && <SaveSheet site={site} path={path} file={file} onSaved={(release) => { close(); stored(release); }} onLine={setWanted} onClose={close} />}
      {open === "uses" && <UsesSheet site={site.name} path={path} onNavigate={onNavigate} onClose={close} />}
      <Questions open={open} path={path} file={file} onClose={close} />
    </FileFrame>
  );
}

const TooLarge = ({ on }: { on: boolean }) => on && <Note tone="error" title="The file is now larger than 2 MB.">Make it smaller, or upload it in Files.</Note>;

/** Leaving is asked about while something is unsaved, and what was saved is said. */
function useStored({ site, path, isNew, dirty, onNavigate }: { site: string; path: string; isNew: boolean; dirty: boolean; onNavigate: Navigate }) {
  const [saved, setSaved] = useState<number | null>(null);
  const refresh = useSiteRefresh(site);
  const letGo = useUnsavedChangesGuard(dirty);
  const stored = (release: number | null) => {
    if (release === null) return;
    setSaved(release);
    refresh();
    if (!isNew) return;
    // The address of a new file is that of a file from now on, and nothing is lost by going there.
    letGo();
    toast({ text: `Release ${sayCount(release)} is saved. dev has the new file` });
    onNavigate(toFile(site, path), { replace: true });
  };
  return { saved, setSaved, stored };
}

const whyRead = (site: Site) => (site.permissions.manage ? `This branch is ${site.branch?.status}, so its files cannot be changed.` : "You can read this file. Only people who manage the site can change it.");

function Actions({ file, can, menu, onSave, onDiscard }: { file: TextOfFile; can: boolean; menu: ReactNode; onSave: () => void; onDiscard: () => void }) {
  return (
    <>
      {file.dirty && !file.fresh && <Button type="button" variant="outline" onClick={onDiscard}>Discard</Button>}
      <Button type="button" disabled={!can} onClick={onSave}>Save…</Button>
      {!file.fresh && menu}
    </>
  );
}

function About({ site, path, file, onUses }: { site: Site; path: string; file: TextOfFile; onUses: () => void }) {
  const n = useFileUses(site.name, path, !file.fresh).data?.total ?? 0;
  if (file.fresh) return <span role="status">New file, not saved yet</span>;
  return (
    <>
      {kindOf(path).word}, release {sayCount(file.base)} in dev. {n > 0 && <Button type="button" variant="link" className="px-1" onClick={onUses}>{isPageFile(path) ? `${plural(n, "page links", "pages link")} here` : `${plural(n, "page uses", "pages use")} this file`}</Button>}
      <span role="status">{file.dirty && mayChange(site) && " Unsaved changes"}</span>
    </>
  );
}

function SavedNote({ site, path, release, onHide }: { site: Site; path: string; release: number | null; onHide: () => void }) {
  const dialog = useSiteDialog();
  const next = environmentAfter(site, DEV);
  const address = site.addresses[DEV] && isPageFile(path) ? `https://${bareAddress(site.addresses[DEV])}${addressPath(path)}` : "";
  const isPublic = next !== undefined && next.release > 0;
  if (release === null) return null;
  return (
    <div role="status" className="flex items-start gap-2.5 rounded-md border bg-ok-surface px-3.5 py-2.5">
      <CircleCheck aria-hidden className="mt-0.5 size-4 shrink-0 text-ok" />
      <div className="min-w-0 flex-1">
        <p><b>Release {sayCount(release)} is saved. dev shows the change.</b>{isPublic && ` Visitors of ${next.name} see it after you promote dev.`}</p>
        <div className="mt-2 flex flex-wrap gap-2">
          {address && <Button asChild variant="outline"><a href={address} {...externalLinkProps(address)}><ExternalLink aria-hidden />Open the page</a></Button>}
          {next && <Button type="button" variant="outline" onClick={() => dialog({ kind: "promote", environment: next.name })}>Promote to {next.name}…</Button>}
        </div>
      </div>
      <IconButton type="button" variant="ghost" label="Hide this message" onClick={onHide}><X aria-hidden /></IconButton>
    </div>
  );
}
