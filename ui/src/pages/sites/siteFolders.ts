import { folderAt, type FolderBody, type Site, type SiteEnvironment, type SiteMedia } from "@/api/portal/hooks/sites";

/** A folder as a person reads it: "Global: Newsroom/live". A project the reader is not on is a project with no name. */
export function libraryLabel(m: Pick<SiteMedia, "scope" | "scope_id" | "folder">, projects: { id: string; name: string }[] = []): string {
  if (m.scope === "project") {
    const name = projects.find((p) => p.id === m.scope_id)?.name;
    return `Project${name ? ` ${name}` : ""}: ${m.folder}`;
  }
  if (m.scope === "persona") return `Persona ${m.scope_id}: ${m.folder}`;
  return `${m.scope === "user" ? "Personal" : "Global"}: ${m.folder}`;
}

/** Who opens a mounted folder's files at an environment's private addresses. */
function privateReaders(env: SiteEnvironment): string {
  if (env.access === "application") return "everyone the application signs in";
  if (env.internal_view) return "everyone signed in to the platform, except people of external personas";
  return "administrators, the site's owner, the people who manage it and whoever it is shared with";
}

/** Who can open the files of a folder the site serves (#3567): the environments with one audience together, in the site's order. */
export function folderReaders(environments: SiteEnvironment[]): { environments: string[]; readers: string }[] {
  const out: { environments: string[]; readers: string }[] = [];
  for (const env of environments) {
    const domains = env.public_domains ?? [];
    const signedIn = privateReaders(env);
    const readers = domains.length > 0 ? `anyone at ${domains.join(" and ")}, and at its other addresses ${signedIn}` : signedIn;
    const same = out.find((g) => g.readers === readers);
    if (same) same.environments.push(env.name);
    else out.push({ environments: [env.name], readers });
  }
  return out;
}

/** Each address's folder of the environment's own in the settings dialog, and whether its records are pages (#3162); undefined is the site's. */
export type OwnFolders = Record<string, { scope: SiteMedia["scope"]; scopeID: string; folder: string; pages: boolean } | undefined>;

export function ownFoldersOf(env: SiteEnvironment): OwnFolders {
  return Object.fromEntries((env.media ?? []).map((m) => [m.prefix, { scope: m.scope, scopeID: m.scope_id ?? "", folder: m.folder, pages: m.content ?? false }]));
}

/** Whether a chosen folder is the one the environment has now, served the same way. */
function unchanged(now: SiteMedia | undefined, want: OwnFolders[string]): boolean {
  if (!now || !want) return !now && !want;
  return now.scope === want.scope && (now.scope_id ?? "") === want.scopeID && now.folder === want.folder && (now.content ?? false) === want.pages;
}

/** The folders a save changes: one to a prefix, with neither a folder nor content for the site's. */
export function folderSaves(site: Site, env: SiteEnvironment, own: OwnFolders): FolderBody[] {
  return (site.media ?? []).flatMap(({ prefix }): FolderBody[] => {
    const raw = own[prefix];
    const want = raw && { ...raw, folder: raw.folder.trim().replace(/^\/+|\/+$/g, "") };
    if (unchanged(env.media?.find((m) => m.prefix === prefix), want)) return [];
    if (!want) return [{ prefix, scope: "", scope_id: "", folder: "" }];
    return [{ prefix, scope: want.scope, scope_id: want.scopeID, folder: want.folder, content: want.pages }];
  });
}

/** What a save did to how folders are served: "Saved. /posts/ in dev now serves files.", "" when none changed. */
export function servesNotice(site: Site, env: SiteEnvironment, saves: FolderBody[]): string {
  const changed = saves.flatMap((f) => {
    const after = f.folder ? f.content : folderAt(site, undefined, f.prefix)?.content;
    if (!!after === !!folderAt(site, env, f.prefix)?.content) return [];
    return [`${f.prefix} in ${env.name} now serves ${after ? "pages" : "files"}.`];
  });
  return changed.length > 0 ? `Saved. ${changed.join(" ")}` : "";
}
