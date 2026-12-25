import { useEffect, useRef, useState } from "react";
import { FilePlus, FolderOpen, Upload } from "lucide-react";

import { useFileFolder, type FileSort } from "@/api/sites/files";
import { DEV, environmentOf, isReadOnly, mayChange, type Site } from "@/api/sites/site";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { Say } from "@/components/ui/say";
import { useDebounced } from "@/lib/useDebounced";
import { sayCount } from "@/lib/values";
import { PromoteBar } from "../releases/PromoteBar";
import { useSiteDialog, type SitePageProps } from "../frame/dialogs";
import { toSite, type Navigate } from "../words";
import { FileDialogs, type FileAsked } from "./FileDialogs";
import { FileFound } from "./FileFound";
import { FolderList } from "./FolderList";

const SORTS: FileSort[] = ["name", "-changed", "-size", "kind"];

/** Which folder is open, and what is searched for, in the address: Back goes to the folder before. */
function useFilePlace(site: string, location: string, onNavigate: Navigate) {
  const q = new URLSearchParams(location.split("#")[0]!.split("?")[1] ?? "");
  const here = { folder: q.get("folder") ?? "", find: q.get("q") ?? "", sort: SORTS.find((s) => s === q.get("sort")) ?? "name", page: Math.max(1, Number(q.get("page")) || 1) };
  const address = (next: Partial<typeof here>) => {
    const to = { ...here, page: 1, ...next };
    const out = new URLSearchParams();
    if (to.folder) out.set("folder", to.folder);
    if (to.find) out.set("q", to.find);
    if (to.sort !== "name") out.set("sort", to.sort);
    if (to.page > 1) out.set("page", String(to.page));
    return toSite(site, `/files${out.toString() ? `?${out}` : ""}`);
  };
  return { ...here, address, set: (next: Partial<typeof here>, replace = true) => onNavigate(address(next), { replace }) };
}
export type FilePlace = ReturnType<typeof useFilePlace>;

/** The files of the release in dev, folder by folder (#3388). */
export function FilesPage({ site, facts, location, onNavigate }: SitePageProps) {
  const place = useFilePlace(site.name, location, onNavigate);
  const [typed, setTyped] = useState(place.find);
  const [asked, setAsked] = useState<FileAsked | null>(null);
  const change = mayChange(site);
  const dev = environmentOf(site, DEV);
  const find = useDebounced(typed.trim(), 300);
  const { find: inAddress, set } = place;
  const sent = useRef(inAddress);
  // What is typed goes to the address after a moment, and Back brings the text before.
  useEffect(() => {
    if (find !== sent.current) {
      sent.current = find;
      set({ find });
    }
  }, [find, set]);
  useEffect(() => {
    if (inAddress !== sent.current) {
      sent.current = inAddress;
      setTyped(inAddress);
    }
  }, [inAddress]);
  if (!dev?.release) return <NoFiles manage={change} onNew={() => setAsked({ kind: "new", path: "" })} asked={asked} onAsked={setAsked} page={{ site, onNavigate }} />;
  return (
    <>
      {change && <PromoteBar site={site} facts={facts} />}
      <div className="flex flex-wrap items-center gap-2">
        <SearchInput type="search" className="min-w-55 flex-1 max-md:basis-full md:max-w-80" value={typed} maxLength={200} placeholder="Search file names and text" aria-label="Search file names and text" onChange={(e) => setTyped(e.target.value)} />
        {change && <><Button type="button" variant="outline" onClick={() => setAsked({ kind: "new", path: place.folder })}><FilePlus aria-hidden />New file…</Button><Button type="button" onClick={() => setAsked({ kind: "upload", path: place.folder })}><Upload aria-hidden />Upload…</Button></>}
      </div>
      <p className="text-muted-foreground">These are the files of release {sayCount(dev.release)} in dev. {sayMay(site, change)}</p>
      {inAddress ? <FileFound site={site} find={inAddress} change={change} onAsk={setAsked} onNavigate={onNavigate} /> : <Folder site={site} place={place} change={change} onAsk={setAsked} onNavigate={onNavigate} />}
      {asked && <FileDialogs site={site} asked={asked} onClose={() => setAsked(null)} onNavigate={onNavigate} onFolder={(folder) => set({ folder, find: "" })} />}
    </>
  );
}

function sayMay(site: Site, change: boolean): string {
  if (change) return "When you save a change, dev shows it right away.";
  return site.permissions.manage && isReadOnly(site) ? `This branch is ${site.branch?.status}, so the files cannot be changed.` : "You can read them. Only people who manage the site can change them.";
}

function Folder({ site, place, change, onAsk, onNavigate }: { site: Site; place: FilePlace; change: boolean; onAsk: (asked: FileAsked) => void; onNavigate: Navigate }) {
  const read = useFileFolder(site.name, place.folder, place.sort, place.page);
  return <FolderList site={site} place={place} read={read} change={change} onAsk={onAsk} onNavigate={onNavigate} />;
}

function NoFiles({ manage, onNew, asked, onAsked, page }: { manage: boolean; onNew: () => void; asked: FileAsked | null; onAsked: (asked: FileAsked | null) => void; page: Pick<SitePageProps, "site" | "onNavigate"> }) {
  const open = useSiteDialog();
  return (
    <>
      <Say icon={FolderOpen} title="There are no files yet" actions={manage && <><Button type="button" onClick={() => open({ kind: "publish", environment: DEV })}><Upload aria-hidden />Publish files…</Button><Button type="button" variant="outline" onClick={onNew}><FilePlus aria-hidden />New file…</Button></>}>
        {manage ? "Publish a folder from your computer, or write the first page here." : "Files appear here after the first release."}
      </Say>
      {asked && <FileDialogs {...page} asked={asked} onClose={() => onAsked(null)} onFolder={() => undefined} />}
    </>
  );
}
