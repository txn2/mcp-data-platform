import { useState, type ReactNode } from "react";

import { mayChange, type Site } from "@/api/sites/site";
import { DownloadStatus } from "@/components/download/DownloadStatus";
import { PageHeader } from "@/components/patterns/PageHeader";
import { ActionMenu } from "@/components/ui/action-menu";
import { FileDialogs, type FileAsked } from "../files/FileDialogs";
import { useFileActions } from "../files/FileRow";
import { baseOf, folderOf } from "../files/kinds";
import { toFile, toSite, type Navigate } from "../words";

const toFolder = (site: Site, path: string) => toSite(site.name, `/files${folderOf(path) ? `?folder=${encodeURIComponent(folderOf(path))}` : ""}`);

export function FileFrame({ site, path, about, actions, onNavigate, children }: { site: Site; path: string; about?: ReactNode; actions?: ReactNode; onNavigate: Navigate; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <PageHeader crumbs={[{ label: site.name, onOpen: () => onNavigate(toSite(site.name)) }, { label: "Files", onOpen: () => onNavigate(toSite(site.name, "/files")) }, ...(folderOf(path) ? [{ label: folderOf(path).slice(0, -1), onOpen: () => onNavigate(toFolder(site, path)) }] : [])]} title={baseOf(path)} subtitle={about} actions={actions} />
      {children}
    </div>
  );
}

interface MenuFile {
  path: string;
  size: number;
  release: number;
  /** Why it cannot be moved or deleted now. */
  blocked?: string;
}

/** The windows over the page of a file, and what is in its menu. */
export function useFileMenu(site: Site, { path, size, release, blocked }: MenuFile, onNavigate: Navigate) {
  const [asked, setAsked] = useState<FileAsked | null>(null);
  const actions = useFileActions(site, release, mayChange(site), setAsked);
  const { groups, destructive } = actions.of(path, size);
  const off = <T extends { reason?: string }>(list: T[]) => (blocked ? list.map((a) => ({ ...a, reason: blocked })) : list);
  return {
    ask: setAsked,
    download: groups[0]!.find((a) => a.id === "download")!.onSelect,
    menu: <ActionMenu label="More actions for this file" variant="outline" groups={[groups[0]!, off(groups[1]!)]} destructive={off(destructive)} />,
    windows: (
      <>
        <DownloadStatus download={actions.download} />
        {asked && <FileDialogs site={site} asked={asked} onClose={() => setAsked(null)} onNavigate={onNavigate} onFolder={() => undefined} onGone={(now) => onNavigate(now ? toFile(site.name, now) : toFolder(site, path), { replace: true })} />}
      </>
    ),
  };
}
