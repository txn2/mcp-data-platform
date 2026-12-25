import type { FolderGrant, PersonaFor, PersonaPage, PersonaParts } from "@/api/admin/hooks/personaPages";
import type { EffectiveAccess } from "@/api/admin/types";
import { FULL_PORTAL, resolvePortal, type PortalAccess, type ResolvedPortal } from "@/lib/portalAccess";
import { levelName, LEVELS, SWITCHES } from "@/lib/portalParts";
import { plural, sayCount } from "@/lib/values";
import { ofN } from "./words";

// What the people of a persona can do in the portal (#3483): what is stored,
// what counts, and both in sentences.

export type PortalDraft = NonNullable<PersonaParts["portal"]>;
export type LevelId = (typeof LEVELS)[number]["id"];
export type SwitchId = (typeof SWITCHES)[number]["id"];

/** What an external person can be given. All else is closed to them, whatever is stored. */
const EXTERNAL: Partial<ResolvedPortal> = {
  assets: "shared", knowledge: "none", catalog: "none", apis: "none", scratch_tables: "none", external_files: "none",
  prompts: false, automations: false, sites: false, search: false, memory: false, verify_assets: false,
};
export const EXTERNAL_SWITCHES: SwitchId[] = ["feedback", "download", "history"];

export const readPortal = (p: PersonaPage): PortalDraft => ({ portal: resolvePortal(p.persona.portal), sharing: p.persona.allow_sharing !== false, messages: Boolean(p.persona.message_people) });

export interface Effective {
  portal: ResolvedPortal;
  sharing: boolean;
  messages: boolean;
}
type Kind = Pick<PersonaPage, "administrator" | "for">;

/** What counts of what is stored: administrators have everything, and external people have a limit. */
export function effectiveOf(p: Kind, d: PortalDraft): Effective {
  const stored = resolvePortal(d.portal);
  if (p.administrator) return { portal: FULL_PORTAL, sharing: true, messages: true };
  if (p.for !== "external") return { portal: stored, sharing: d.sharing, messages: d.messages };
  const none = stored.resources === "none";
  return { portal: { ...stored, ...EXTERNAL, resources: none ? "none" : "shared", uploads: !none && stored.uploads }, sharing: false, messages: false };
}

/** "11 of 16 parts", for a card that only names it. */
export function portalText(p: PersonaPage): string {
  if (p.for === "external") return "Only what is shared with them";
  if (p.administrator) return "Everything, and Administration";
  const portal = resolvePortal(p.persona.portal);
  const open = LEVELS.filter((l) => portal[l.id] !== "none").length + SWITCHES.filter((s) => portal[s.id]).length;
  return `${ofN(open, LEVELS.length + SWITCHES.length)} parts`;
}

/* ---------- levels ---------- */

/** The files of an external person: one choice for what is stored as two. */
export const EXTERNAL_FILES = [{ value: "none", label: "No access" }, { value: "shared", label: "Read their own folder" }, { value: "upload", label: "Also add files to it" }];
export const externalFiles = (p: PortalAccess) => {
  if (p.resources === "none") return "none";
  return p.uploads ? "upload" : "shared";
};
export const withExternalFiles = (p: PortalAccess, value: string): PortalAccess => ({ ...p, resources: value === "none" ? "none" : "shared", uploads: value === "upload" });

const EXTERNAL_SAYS: Record<string, string> = {
  none: "They have no page Resources and no files.",
  shared: "They read their own folder and what is shared with them.",
  upload: "They add files to their own folder. Administrators see them, and people whose persona has External files.",
};

const SAYS: Record<LevelId, Record<string, string>> = {
  assets: { shared: "They open what is shared with them. They cannot make assets or collections here.", own: "They make assets and collections, and open what is shared with them." },
  resources: {
    none: "The page Resources is closed to them.",
    shared: "They read their own folder, the folder of the persona and Global. They cannot add files.",
    own: "They add files to their own folder. They read Global. They do not see the folder of the persona.",
    persona: "They add, replace and delete files in their own folder and in the folder of the persona. They read Global.",
  },
  knowledge: { none: "Knowledge is closed to them.", read: "They read the pages.", write: "They write, change and delete pages." },
  catalog: { none: "The catalog is closed to them.", read: "They look up tables and what they mean.", write: "They change descriptions, owners and tags." },
  apis: { none: "The page APIs is closed to them.", browse: "They read which operations there are. They see only what the rules under “API operations” allow." },
  scratch_tables: { none: "The page Scratch tables is closed to them.", list: "They see the tables on the connections of the persona.", register: "They see the tables on the connections of the persona, and make new ones from files." },
  external_files: { none: "They do not see the files of external people.", view: "They open the files in the folder of every external person.", manage: "They open, add, rename, replace, move, delete and share the files in the folder of every external person." },
};

/** What a level lets these people do, in a sentence. */
export function sayLevel(p: Kind, id: LevelId, value: string, folders: number): string {
  if (p.for === "external" && id === "resources") return EXTERNAL_SAYS[value] ?? "";
  if (p.administrator && id === "resources") return "They add, replace and delete files in every folder: their own, those of all personas and Global.";
  const say = SAYS[id][value] ?? "";
  if (id !== "resources" || folders === 0 || !["own", "persona"].includes(value)) return say;
  return say.replace("They read Global", `They read Global and write to ${plural(folders, "folder")} in it`);
}

export const SWITCH_SAYS: Record<SwitchId | "sharing" | "messages", string> = {
  feedback: "Write and answer comments, and sign off.",
  prompts: "Open the prompt library.",
  automations: "Open automations, applications and the list of approvals.",
  sites: "Open the page Sites. Someone who is given a site can open it without this.",
  search: "Use the search of the portal.",
  memory: "Open Memory and Insights.",
  download: "Save an asset or a file as a PDF. Without it they can still download files.",
  history: "See earlier versions of assets that others share with them to view. Owners and editors always see them.",
  verify_assets: "Mark an asset as verified, and take the mark away.",
  sharing: "Share what they own with a person, a persona or a channel.",
  messages: "Name other people as receivers of a message or a report, from an assistant or an automation. Up to 100 people in an hour.",
};

const off = (level: string) => level === "";
/** What an assistant can still do with a tool while the part is closed here. */
const STILL: Partial<Record<LevelId | SwitchId, [tool: string, can: string, closed: (level: string) => boolean]>> = {
  assets: ["save_asset", "can still save assets", (l) => l === "shared"],
  resources: ["manage_resource", "can still add and change files", (l) => l === "none" || l === "shared"],
  knowledge: ["apply_knowledge", "can still change Knowledge", (l) => l !== "write"],
  catalog: ["apply_knowledge", "can still change the catalog", (l) => l !== "write"],
  apis: ["api_invoke_endpoint", "can still call APIs", (l) => l === "none"],
  scratch_tables: ["manage_table", "can still make scratch tables", (l) => l !== "register"],
  feedback: ["manage_feedback", "can still read and write comments", off],
  sites: ["manage_site", "can still work on sites", off],
  automations: ["run_script", "can still start automations", off],
  prompts: ["manage_prompt", "can still change prompts", off],
  search: ["search", "can still search", off],
  memory: ["memory_manage", "can still read the memories of everyone with this persona", off],
};

const canCall = (report: EffectiveAccess | undefined, tool: string) => Boolean(report?.tools.items.some((t) => t.name === tool && t.callable));

export function sayStill(p: Kind, id: LevelId | SwitchId, value: string, report?: EffectiveAccess): string {
  const still = STILL[id];
  if (!still || p.for === "external" || !still[2](value) || !canCall(report, still[0])) return "";
  return `${p.for === "program" ? "It" : "Their assistants"} ${still[1]}, with the tool ${still[0]}.`;
}

/* ---------- what a save changes ---------- */

const onOff = (on: unknown) => (on ? "On" : "Off");

export interface Setting {
  id: string;
  label: string;
  value: string;
  open: boolean;
}

/** Every setting with its value in words. */
export function valuesOf(kind: PersonaFor, { portal, sharing, messages }: PortalDraft): Setting[] {
  const files = externalFiles(portal);
  const levels = LEVELS.map(({ id, label, options }) => (kind === "external" && id === "resources"
    ? { id, label, value: EXTERNAL_FILES.find((o) => o.value === files)!.label, open: files !== "none" }
    : { id, label, value: levelName(id, portal[id]), open: portal[id] !== options[0]!.value }));
  return [
    ...levels,
    ...SWITCHES.map(({ id, label }) => ({ id, label, value: onOff(portal[id]), open: Boolean(portal[id]) })),
    { id: "sharing", label: "Sharing", value: onOff(sharing), open: sharing },
    { id: "messages", label: "Messages to people", value: onOff(messages), open: messages },
  ];
}

const compared = (d: PortalDraft) => JSON.stringify([valuesOf("internal", d), Boolean(d.portal.uploads)]);
export const samePortal = (a: PortalDraft, b: PortalDraft) => compared(a) === compared(b);

/* ---------- the summary ---------- */

export interface SummaryLine {
  label: string;
  value: string | string[];
  /** The tab that says more. */
  tab?: "tools" | "api";
}

type Side = "reads" | "changes";
const LEVEL_IS: Record<LevelId, Record<Side, string[]>> = {
  assets: { reads: [], changes: ["own"] }, resources: { reads: ["shared"], changes: ["own", "persona"] }, knowledge: { reads: ["read"], changes: ["write"] }, catalog: { reads: ["read"], changes: ["write"] },
  apis: { reads: ["browse"], changes: [] }, scratch_tables: { reads: ["list"], changes: ["register"] }, external_files: { reads: ["view"], changes: ["manage"] },
};
const PAGES: SwitchId[] = ["feedback", "prompts", "automations", "sites", "search", "memory"];

const addsFiles = (portal: ResolvedPortal) => portal.uploads && portal.resources !== "none";
const levelsThat = (portal: ResolvedPortal, side: Side) =>
  LEVELS.filter(({ id }) => (id === "resources" && addsFiles(portal) ? side === "changes" : LEVEL_IS[id][side].includes(portal[id]))).map((l) => l.label);
const switched = (portal: ResolvedPortal, on: boolean, pages: boolean) => SWITCHES.filter((s) => PAGES.includes(s.id) === pages && portal[s.id] === on).map((s) => s.label);

/** The same folders, said of one program. */
const ofProgram = (text: string) => text.replace(/^Their/, "Its").replace(/\bthey add\b/g, "it adds");

function sayFolders(p: Kind, now: Effective, grants: FolderGrant[]): string {
  const text = foldersOf(p, now, grants);
  return p.for === "program" ? ofProgram(text) : text;
}

function foldersOf(p: Kind, { portal }: Effective, grants: FolderGrant[]): string {
  if (p.administrator) return "Every folder, and they add files in all of them";
  if (portal.resources === "none") return "None";
  if (p.for === "external") return portal.uploads ? "Their own, and they add files there" : "Their own, only to read";
  const global = grants.length > 0 ? `Global to read, and ${plural(grants.length, "folder")} in it to write` : "Global, only to read";
  if (portal.resources === "own") return `Their own, and they add files there. ${global}`;
  if (portal.resources === "persona") return `Their own and the persona’s, and they add files in both. ${global}`;
  return "Their own, the persona’s and Global, only to read";
}

function sayTools(p: Kind, { tools, connections }: EffectiveAccess): string {
  if (p.for === "external") return "No tool at all";
  const n = tools.callable === tools.total ? `All ${sayCount(tools.total)} tools` : `${sayCount(tools.callable)} of ${sayCount(tools.total)} tools`;
  return `${n}, on ${sayCount(connections.allowed)} of ${sayCount(connections.total)} connections`;
}

function sayOperations(p: Kind, portal: ResolvedPortal, { api_operations: { items, callable, total } }: EffectiveAccess): string {
  if (p.for === "external") return "None";
  const seen = items.filter((o) => ["open", "rule_allow", "tool"].includes(o.decision)).length;
  if (portal.apis !== "none" && seen !== callable) return `Assistants: ${callable ? `${sayCount(callable)} of ${sayCount(total)}` : "none"}. In the portal they see ${sayCount(seen)} of ${sayCount(total)}`;
  return callable ? `${sayCount(callable)} of ${sayCount(total)} on its connections` : "None";
}

function sayMemory(p: Kind, report: EffectiveAccess): string {
  const can = canCall(report, "memory_manage");
  if (p.for === "program") return can ? "It reads the memories of everyone with this persona" : "It cannot list memories";
  return can ? "Assistants read the memories of everyone with this persona" : "Assistants cannot list memories";
}

function saySharing(p: Kind, can: boolean): string {
  if (p.for === "program") return can ? "It shares what it owns" : "It cannot share";
  return can ? "They share what they own" : "They cannot share";
}

/** Everything the persona allows, in lines to compare before and after. */
export function summaryOf(p: Kind, d: PortalDraft, report: EffectiveAccess, grants: FolderGrant[]): SummaryLine[] {
  const now = effectiveOf(p, d);
  const { portal } = now;
  return [
    { label: p.for === "program" ? "Tools" : "Assistants", value: sayTools(p, report), tab: "tools" },
    { label: "API operations", value: sayOperations(p, portal, report), tab: p.for === "external" ? undefined : "api" },
    { label: "Can change", value: levelsThat(portal, "changes") },
    { label: "Can only read", value: [...(portal.assets === "shared" ? ["Assets shared with them"] : []), ...levelsThat(portal, "reads")] },
    { label: "Can use", value: switched(portal, true, true) },
    { label: "Can also do", value: switched(portal, true, false) },
    { label: "Closed", value: [...LEVELS.filter((l) => portal[l.id] === "none").map((l) => l.label), ...switched(portal, false, true)] },
    { label: "Folders", value: sayFolders(p, now, grants) },
    { label: "Sharing", value: saySharing(p, now.sharing) },
    { label: "Messages to people", value: now.messages ? "Yes, by name" : "No" },
    { label: "Memory", value: sayMemory(p, report) },
    { label: "Administration", value: p.administrator ? "Yes" : "No" },
  ];
}
