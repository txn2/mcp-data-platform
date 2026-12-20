import type { UserProfile } from "@/stores/auth";
import { scopeLabel } from "./shared";
import { resolvePortal } from "@/lib/portalAccess";
import { sortNames } from "@/lib/sortByName";

/** A resource library, named the way the create API names it. */
export interface ScopeTarget {
  scope: "user" | "persona" | "global" | "project";
  scope_id: string;
}

/**
 * memberPersonas is the personas the caller holds: /me names several joined
 * by "+" (#2882), primary first, and each is a folder of its own.
 */
export function memberPersonas(user: UserProfile | null): string[] {
  return (user?.persona ?? "").split("+").filter(Boolean);
}

/**
 * writesPersonaFolder reports whether the caller adds to persona's folder
 * (#2899): the server names those folders on /me, read from each persona's
 * Resources level, and answers an upload and a move by the same list
 * (resource.PersonaFoldersWritten, pkg/resource/permission.go).
 */
export function writesPersonaFolder(user: UserProfile | null, persona: string): boolean {
  return !!persona && (user?.write_persona_folders ?? []).includes(persona) && memberPersonas(user).includes(persona);
}

/**
 * isPlatformAdmin mirrors the function of the same name in
 * pkg/resource/permission.go: the persona-resolved admin flag the server sends
 * on /me, or either unprefixed platform role.
 *
 * Exported because it is also what decides whether a page fetches the
 * deployment's persona list: the libraries an administrator may move a
 * resource into include every persona, which the caller's own claims do not
 * name.
 */
export function isPlatformAdmin(user: UserProfile | null): boolean {
  if (!user) return false;
  const roles = user.roles ?? [];
  return user.is_admin || roles.includes("admin") || roles.includes("platform-admin");
}

/**
 * A top-level folder of the Resources page (#1872): My Resources, Global, one
 * per persona the caller can read, and -- for a platform administrator -- one
 * per person under People.
 *
 * Each is a scope internally; the page never calls it anything but a folder.
 */
export interface ResourceRoot {
  /** The key the address names it by: "user", "global", a persona, or "person:<id>". */
  key: string;
  /** What the tree, the path bar and every location call it. */
  label: string;
  /** Where a write lands: an upload, a new folder, a folder move. */
  target: ScopeTarget;
  /**
   * What a read is narrowed by. My Resources names no id, so the server reads
   * every key the caller's own files are stored under (subject and address).
   */
  params: { scope: string; scope_id?: string };
  /**
   * The files shared with the caller (#2258): no folder of its own, listed
   * from the shares rather than by scope, and nothing can be written there.
   */
  shared?: boolean;
  /** An external person's own folder, reached through External files (#2290). */
  external?: boolean;
  /** A project's folder, reached through Projects (#2989). */
  project?: boolean;
}

/** folderItemID names a folder as an item (resource.ScopeFilter.FolderItemID): its library, then its path. */
export function folderItemID({ target }: Pick<ResourceRoot, "target">, path: string): string {
  return [target.scope, ...(target.scope === "global" ? [] : [target.scope_id]), path].join("/");
}

/** The key of the files shared with the caller. */
export const SHARED_ROOT_KEY = "shared-with-me";

/** The key prefix of a person's folder under People. */
export const PERSON_PREFIX = "person:";

/** The top-level folder a page opens on. */
export const DEFAULT_ROOT = "user";

/** The label of the administrator's folder of people. */
export const PEOPLE_LABEL = "People";

/** The key prefix of an external person's folder under External files. */
export const EXTERNAL_PREFIX = "external:";

/** The key prefix of a project's folder under Projects (#2989). */
export const PROJECT_PREFIX = "project:";

/** The label of the folder of the reader's projects (#2989). */
export const PROJECTS_LABEL = "Projects";

/**
 * projectRoot is one project's Resources folder (#2989): its files live in
 * Resources like any file, named by the project and stored under its scope.
 */
export function projectRoot(id: string, name = ""): ResourceRoot {
  return {
    key: PROJECT_PREFIX + id,
    label: name || "Project",
    target: { scope: "project", scope_id: id },
    params: { scope: "project", scope_id: id },
    project: true,
  };
}

/** The label of the folder of external people's folders (#2290). */
export const EXTERNAL_FILES_LABEL = "External files";

/**
 * externalFilesLevel is the caller's External files level (#2290), as the
 * server applies it: an administrator manages.
 */
export function externalFilesLevel(user: UserProfile | null): "none" | "view" | "manage" {
  if (isPlatformAdmin(user)) return "manage";
  if (!user) return "none";
  return resolvePortal(user.portal).external_files;
}

/** externalRoot is one external person's folder, named by them and their persona. */
export function externalRoot(f: { scope_id: string; email: string; name?: string; persona: string; persona_display_name?: string }): ResourceRoot {
  return {
    key: EXTERNAL_PREFIX + f.scope_id,
    label: `${f.name || f.email} (${f.persona_display_name || f.persona})`,
    target: { scope: "user", scope_id: f.scope_id },
    params: { scope: "user", scope_id: f.scope_id },
    external: true,
  };
}

/**
 * personasFor is the personas a caller sees a folder for: the ones they hold
 * and -- for a platform administrator -- every persona the deployment defines.
 *
 * An administrator's list is the whole deployment because their authority is
 * the whole deployment: CanWriteScope lets them upload into any persona and
 * ListScopes lets them list any persona, so a tree built from membership alone
 * would hide folders they own material in (#1553).
 */
function personasFor(user: UserProfile | null, personaNames: string[]): string[] {
  if (!user) return [];
  const mine = memberPersonas(user);
  const all = isPlatformAdmin(user) ? [...personaNames, ...mine] : mine;
  return sortNames(new Set(all));
}

function personaRoot(name: string): ResourceRoot {
  return {
    key: name,
    label: name,
    target: { scope: "persona", scope_id: name },
    params: { scope: "persona", scope_id: name },
  };
}

/**
 * rootsFor is the top-level folders in the order the tree lists them: the
 * caller's own, Global, then each persona. People is not among them: it is a
 * folder of folders, loaded when it is opened.
 */
export function rootsFor(user: UserProfile | null, personaNames: string[]): ResourceRoot[] {
  const external = resolvePortal(user?.portal).external;
  return [
    {
      key: "user",
      label: "My Resources",
      target: { scope: "user", scope_id: user?.user_id ?? "" },
      params: { scope: "user" },
    },
    {
      key: SHARED_ROOT_KEY,
      label: "Shared with me",
      target: { scope: "user", scope_id: "" },
      params: { scope: "user" },
      shared: true,
    },
    // A person of an external persona never reads Global (#2257).
    ...(external
      ? []
      : [
          {
            key: "global",
            label: "Global",
            target: { scope: "global" as const, scope_id: "" },
            params: { scope: "global" },
          },
        ]),
    // A persona at the own level reaches no persona folder (#2225), and a
    // person of an external persona reads only their own folder (#2290).
    ...(resourcesLevel(user) === "own" || external ? [] : personasFor(user, personaNames).map(personaRoot)),
  ];
}

/**
 * resourcesLevel is the caller's Resources level (#2225), as the server applies
 * it to every resources route: an administrator's is always the highest.
 */
function resourcesLevel(user: UserProfile | null): string {
  if (isPlatformAdmin(user)) return "persona";
  return resolvePortal(user?.portal).resources;
}

/** personRoot is one person's folder under People, named by their address. */
export function personRoot(scopeID: string, email = ""): ResourceRoot {
  return {
    key: PERSON_PREFIX + scopeID,
    label: email || scopeID,
    target: { scope: "user", scope_id: scopeID },
    params: { scope: "user", scope_id: scopeID },
  };
}

/**
 * rootFor resolves the key an address names. A persona the tree does not list
 * is still resolved, because the persona list arrives after the page does and a
 * pasted link has to keep its place.
 */
export function rootFor(
  key: string,
  roots: ResourceRoot[],
  emailOf?: (id: string) => string,
  externalOf?: (id: string) => ResourceRoot | undefined,
): ResourceRoot {
  return roots.find((r) => r.key === key) ?? prefixedRoot(key, emailOf, externalOf) ?? personaRoot(key);
}

/** prefixedRoot resolves a key naming a folder under Projects, External files or People. */
function prefixedRoot(
  key: string,
  emailOf?: (id: string) => string,
  externalOf?: (id: string) => ResourceRoot | undefined,
): ResourceRoot | undefined {
  if (key.startsWith(PROJECT_PREFIX)) return projectRoot(key.slice(PROJECT_PREFIX.length));
  if (key.startsWith(EXTERNAL_PREFIX)) {
    const id = key.slice(EXTERNAL_PREFIX.length);
    return externalOf?.(id) ?? { ...personRoot(id), key, external: true };
  }
  if (key.startsWith(PERSON_PREFIX)) {
    const id = key.slice(PERSON_PREFIX.length);
    return personRoot(id, emailOf?.(id) ?? "");
  }
  return undefined;
}

/** The libraries no one person holds, each by the key its folder has. */
const SHARED_SCOPES: Record<string, (id: string) => string> = {
  global: () => "global",
  persona: (id) => id,
  project: (id) => PROJECT_PREFIX + id,
};

/**
 * rootOfResource is the top-level folder a file is filed in, which is where a
 * search hit shows it is and where Show in folder opens (#2293): a search runs
 * over every library the caller reads, not the folder in view. The caller's own
 * files are stored under their subject or their address; anyone else's personal
 * file is that person's folder under People, or under External files when it
 * is one. A project's file is its project's folder under Projects (#2989):
 * roots names the projects the reader is on, so it carries the project's name.
 */
export function rootOfResource(
  r: { scope: string; scope_id?: string },
  user: UserProfile | null,
  roots: ResourceRoot[],
  emailOf?: (id: string) => string,
  externalOf?: (id: string) => ResourceRoot | undefined,
): ResourceRoot {
  const id = r.scope_id ?? "";
  const shared = SHARED_SCOPES[r.scope];
  if (shared) return rootFor(shared(id), roots);
  if (user && (id === user.user_id || (!!user.email && id === user.email))) return rootFor(DEFAULT_ROOT, roots);
  const external = externalOf?.(id);
  if (external) return external;
  return rootFor(PERSON_PREFIX + id, roots, emailOf);
}

/**
 * displayPath writes a location the way the page shows it: a path from the
 * top-level folder, `/Global/data/weekly`, with a person's folder under People.
 */
export function displayPath(root: ResourceRoot, path: string): string {
  const head = `${groupHead(root)}/${root.label}`;
  return path ? `${head}/${path}` : head;
}

/** groupHead is the folder of folders a root is listed under, or nothing for a top-level one. */
export function groupHead(root: ResourceRoot): string {
  if (root.key.startsWith(PERSON_PREFIX)) return `/${PEOPLE_LABEL}`;
  if (root.external) return `/${EXTERNAL_FILES_LABEL}`;
  if (root.project) return `/${PROJECTS_LABEL}`;
  return "";
}

/**
 * uploadTargets lists the libraries this caller may add a file to: the move
 * targets the caller writes (CanWriteScope).
 *
 * It is what the upload dialog offers when the view names no single library --
 * the All view, which every page now opens on. Without it the Upload control
 * would be admin-only there, and an ordinary reader would have to narrow to
 * their own library before they could add anything to it.
 */
export function uploadTargets(
  user: UserProfile | null,
  personaNames: string[],
): MoveTarget[] {
  if (!user) return [];
  return moveTargets(user, personaNames).filter((t) => canWriteScope(user, t));
}

/**
 * withheldUploadPersonas lists the persona folders this caller reads and does
 * not add to (#1866, #2899): their persona's Resources level reads it. The
 * upload dialogs name them, so a folder missing from the destination list
 * reads as a setting with a way to change it rather than a missing feature.
 */
export function withheldUploadPersonas(user: UserProfile | null): string[] {
  if (!user || isPlatformAdmin(user) || resourcesLevel(user) === "own") return [];
  if (resolvePortal(user.portal).external) return [];
  return memberPersonas(user).filter((p) => !writesPersonaFolder(user, p));
}

/**
 * canWriteScope answers, for the browser, the question CanWriteScope answers
 * for the request (pkg/resource/permission.go): may this caller add to this
 * library? Deriving the Upload control from the same rule is what keeps the
 * page from offering an upload the server will refuse — or, worse, silently
 * redirect into the caller's own library.
 *
 * It reads the caller's identity and nothing else. Which page is asking is not
 * part of the question: the server grants a platform administrator every
 * library whatever route the request came in on, and a control that recognizes
 * that authority well enough to say where else to exercise it, while refusing
 * to offer it here, is a defect rather than a safeguard (#1527).
 *
 * A null target is the admin "all" tab, which names no single library; the
 * dialog's own scope picker chooses there.
 */
export function canWriteScope(user: UserProfile | null, target: ScopeTarget | null): boolean {
  if (!user) return false;
  if (isPlatformAdmin(user)) return true;
  if (!target) return false;
  // The Resources level narrows it (#2225): Read writes nothing, Own folder
  // writes only the caller's own.
  const level = resourcesLevel(user);
  if (level === "none") return false;
  // Read writes nothing, but for a person of an external persona whose
  // persona lets them upload, to their own folder (#2258).
  if (level === "shared") return uploads(user) && target.scope === "user" && holdsScope(user, target);
  if (level === "own" && target.scope !== "user") return false;
  return holdsScope(user, target);
}

/** uploads reports whether the caller's external persona lets them upload. */
function uploads(user: UserProfile): boolean {
  const p = resolvePortal(user.portal);
  return p.external && p.uploads;
}

/**
 * holdsScope is the authority a caller has over one library as themselves,
 * with no platform-admin override: their own library, and a persona folder the
 * server says they write (#2899). Global is nobody's by this rule — reaching it is the
 * platform-admin override, which canWriteScope applies above.
 */
function holdsScope(user: UserProfile, target: ScopeTarget): boolean {
  switch (target.scope) {
    case "user":
      return target.scope_id !== "" && target.scope_id === user.user_id;
    case "persona":
      return writesPersonaFolder(user, target.scope_id);
    case "global":
    case "project":
      // A project's folder is written by its Leads and Members, which the
      // project page reads off the caller's role (#2892).
      return false;
  }
}

/** How one library is described to the person looking at it. */
export interface LibraryCopy {
  /** The library's name, as the destination line states it. */
  name: string;
  /** Who can see a file added to it. */
  audience: string;
  /** Where its material comes from, for a library the caller cannot add to. */
  source: string;
}

/**
 * UPLOADS_OFF is what a person whose own folder they cannot add to is told
 * (#2744): an external persona without uploads, or a persona whose Resources
 * level reads only. Without it the folder showed no control and no reason.
 */
export const UPLOADS_OFF = "Uploads are not turned on for you. An administrator turns them on in your persona.";

/** libraryCopy states what a library is, for the destination line and for the
 * read-only note that stands in for the Upload control. For a person of an
 * external persona, their own folder is also read by staff whose persona has
 * External files and by administrators (#2290), and the line says so. */
export function libraryCopy(target: ScopeTarget | null, user: UserProfile | null = null): LibraryCopy {
  if (target?.scope === "global") {
    return {
      name: "Global",
      audience: "Everyone signed in can see it.",
      source: "Published by platform administrators for everyone signed in.",
    };
  }
  if (target?.scope === "persona") return personaFolderCopy(target.scope_id, user);
  if (target?.scope === "project") {
    return {
      name: "This project's Resources",
      audience: "Everyone on the project's team can see it; its Leads and Members add to it.",
      source: "Resources the project's Leads and Members added.",
    };
  }
  return {
    name: "My Resources",
    audience: resolvePortal(user?.portal).external
      ? "You, staff who look after files from outside the organization, and administrators can see it."
      : "Only you can see it.",
    source: "Files added to your folder appear here. Files shared with you are under Shared with me.",
  };
}

/** personaFolderCopy states a persona folder for the caller: shared by its people, or read only to them (#2899). */
function personaFolderCopy(name: string, user: UserProfile | null): LibraryCopy {
  const readOnly = `Everyone in the ${name} persona can see it. Your persona's Resources setting lets you read this folder, not add to it; an administrator changes that in the persona.`;
  const reads = !!user && !isPlatformAdmin(user) && !writesPersonaFolder(user, name);
  return {
    name: `${name} persona`,
    audience: reads ? readOnly : `Everyone in the ${name} persona shares this folder: they see, add, replace and delete its files.`,
    source: readOnly,
  };
}

/** ownFolderReadOnly reports whether root is the caller's own folder and they cannot add to it. */
export function ownFolderReadOnly(root: ResourceRoot, canWrite: boolean): boolean {
  return root.key === "user" && !canWrite;
}

/**
 * One library a resource may be moved into, and how the picker names it.
 *
 * PERSON_TARGET is the administrator's open-ended option: a named person's
 * library, addressed by email rather than chosen from a list, because the
 * platform has no roster of every user's library to enumerate.
 */
export interface MoveTarget extends ScopeTarget {
  label: string;
}

/** The select value that stands for "a named person's library". */
export const PERSON_TARGET = "__person__";

/**
 * moveTargets lists the libraries this caller may move a resource into, in the
 * order the picker offers them.
 *
 * It mirrors CanMoveToLibrary (pkg/resource/permission.go), which is the upload
 * rule (#2899): a persona folder is offered when the caller writes it.
 *
 * A platform administrator is offered every target the server would accept:
 * every persona, the global library, and a named person's library. That holds
 * wherever the picker is drawn — the authority is the identity's, not the
 * page's (#1527).
 *
 * personaNames is the deployment's full persona list, which a page fetches only
 * for a platform administrator; everyone else's personas are the ones their own
 * claims name, so a caller handed a list they hold no authority over is still
 * offered nothing from it.
 */
export function moveTargets(user: UserProfile | null, personaNames: string[]): MoveTarget[] {
  if (!user) return [];
  const admin = isPlatformAdmin(user);
  const targets: MoveTarget[] = [];

  if (user.user_id) {
    targets.push({
      scope: "user",
      scope_id: user.user_id,
      label: "My Resources",
    });
  }

  // The caller's own personas are kept alongside the fetched list rather than
  // replaced by it, so an administrator whose persona list has not arrived yet
  // is still offered the personas they belong to. Deduplicated because either
  // source can name the same persona, and offered in name order between "My
  // Resources" and the administrator's entries (#2389). Anyone else is offered
  // the persona folders they write (#2899).
  const personas = sortNames(new Set<string>([
    ...(admin ? [...personaNames, ...memberPersonas(user)] : memberPersonas(user).filter((p) => writesPersonaFolder(user, p))),
  ]));
  for (const name of personas) {
    targets.push({
      scope: "persona",
      scope_id: name,
      label: `${name} persona`,
    });
  }

  if (admin) {
    targets.push({ scope: "global", scope_id: "", label: "Global" });
    targets.push({
      scope: "user",
      scope_id: PERSON_TARGET,
      label: "A person's folder...",
    });
  }
  return targets;
}

/**
 * targetKey identifies a library as one string, so a select can hold it in a
 * single value. The scope alone is not enough (two personas differ only by id)
 * and the id alone is not either (a persona and a person could share a name).
 */
export function targetKey(t: ScopeTarget): string {
  return `${t.scope}:${t.scope_id}`;
}

/**
 * currentLibrary names the library a resource is in now, as a picker option.
 *
 * It is always offered even when the caller could not move the resource there,
 * because leaving the file where it is has to be expressible.
 *
 * A user library that is not the caller's own is named by the address it is
 * keyed on when that is an address; a scope id that is a subject identifier is
 * described rather than printed, because a raw UUID names nobody to the person
 * reading it.
 */
export function currentLibrary(target: ScopeTarget, user: UserProfile | null): MoveTarget {
  if (target.scope === "persona") return { ...target, label: `${target.scope_id} persona` };
  return { ...target, label: scopeLabel(target.scope, target.scope_id, user) };
}

/**
 * libraryOptions is what the Library picker shows: the libraries this caller may
 * move to, with the library the resource is in now first and never duplicated.
 *
 * An empty result means there is nowhere to move this resource, and the field is
 * not shown at all -- a picker whose only entry is where the file already sits
 * is a control that cannot do anything.
 */
export function libraryOptions(
  target: ScopeTarget,
  user: UserProfile | null,
  personaNames: string[],
): MoveTarget[] {
  const current = currentLibrary(target, user);
  const rest = moveTargets(user, personaNames).filter(
    (t) => targetKey(t) !== targetKey(current),
  );
  if (rest.length === 0) return [];
  return [current, ...rest];
}
