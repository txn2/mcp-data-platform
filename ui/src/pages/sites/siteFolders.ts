import type { FolderBody, Site, SiteEnvironment, SiteMedia } from "@/api/portal/hooks/sites";

/** A folder as a person reads it: "Global: Newsroom/live". */
export function libraryLabel(m: Pick<SiteMedia, "scope" | "scope_id" | "folder">): string {
  if (m.scope === "persona") return `Persona ${m.scope_id}: ${m.folder}`;
  return `${m.scope === "user" ? "Personal" : "Global"}: ${m.folder}`;
}

/** Each address's folder of the environment's own in the settings dialog; undefined is the site's. */
export type OwnFolders = Record<string, { scope: SiteMedia["scope"]; scopeID: string; folder: string } | undefined>;

export function ownFoldersOf(env: SiteEnvironment): OwnFolders {
  return Object.fromEntries((env.media ?? []).map((m) => [m.prefix, { scope: m.scope, scopeID: m.scope_id ?? "", folder: m.folder }]));
}

/** Whether a chosen folder is the one the environment has now. */
function unchanged(now: SiteMedia | undefined, want: OwnFolders[string]): boolean {
  if (!now || !want) return !now && !want;
  return now.scope === want.scope && (now.scope_id ?? "") === want.scopeID && now.folder === want.folder;
}

/** The folders a save changes: one to a prefix, with no folder for the site's. */
export function folderSaves(site: Site, env: SiteEnvironment, own: OwnFolders): FolderBody[] {
  return (site.media ?? []).flatMap(({ prefix }) => {
    const raw = own[prefix];
    const want = raw && { ...raw, folder: raw.folder.trim().replace(/^\/+|\/+$/g, "") };
    if (unchanged(env.media?.find((m) => m.prefix === prefix), want)) return [];
    return [{ prefix, scope: want?.scope ?? ("" as const), scope_id: want?.scopeID ?? "", folder: want?.folder ?? "" }];
  });
}
