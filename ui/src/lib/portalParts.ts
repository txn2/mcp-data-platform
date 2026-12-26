import type { PortalAccess } from "./portalAccess";

// The parts of the portal that a persona opens, and how far (#3483): one list
// for the pages of personas and of users, in the order they are shown.

type Leveled = "assets" | "resources" | "knowledge" | "catalog" | "apis" | "scratch_tables" | "external_files";
type Switched = "feedback" | "prompts" | "automations" | "sites" | "search" | "memory" | "download" | "history" | "verify_assets";

export interface PortalLevel {
  value: string;
  label: string;
}

/** The parts with levels, the lowest first. */
export const LEVELS: { id: Leveled & keyof PortalAccess; label: string; options: PortalLevel[] }[] = [
  { id: "assets", label: "Assets", options: [{ value: "shared", label: "Only shared with them" }, { value: "own", label: "Create their own" }] },
  { id: "resources", label: "Resources", options: [{ value: "none", label: "No access" }, { value: "shared", label: "Read shared folders" }, { value: "own", label: "Also upload to their own folder" }, { value: "persona", label: "Also write to the persona’s folder" }] },
  { id: "knowledge", label: "Knowledge", options: [{ value: "none", label: "No access" }, { value: "read", label: "Read" }, { value: "write", label: "Read and edit" }] },
  { id: "catalog", label: "Catalog", options: [{ value: "none", label: "No access" }, { value: "read", label: "Read" }, { value: "write", label: "Read and edit" }] },
  { id: "apis", label: "APIs", options: [{ value: "none", label: "No access" }, { value: "browse", label: "Read" }] },
  { id: "scratch_tables", label: "Scratch tables", options: [{ value: "none", label: "No access" }, { value: "list", label: "See them" }, { value: "register", label: "Also create them" }] },
  { id: "external_files", label: "External files", options: [{ value: "none", label: "No access" }, { value: "view", label: "Open them" }, { value: "manage", label: "Also change them" }] },
];

/** The parts that are open or closed. */
export const SWITCHES: { id: Switched & keyof PortalAccess; label: string }[] = [
  { id: "feedback", label: "Feedback" }, { id: "prompts", label: "Prompts" }, { id: "automations", label: "Automations" }, { id: "sites", label: "Sites" },
  { id: "search", label: "Search" }, { id: "memory", label: "Memory" }, { id: "download", label: "PDF export" }, { id: "history", label: "Earlier versions" }, { id: "verify_assets", label: "Verify assets" },
];

const MORE: Record<string, string> = { uploads: "Uploads to their own folder", sharing: "Sharing", messages: "Messages to people" };
const NAMES = new Map<string, string>([...LEVELS.map((l) => [l.id, l.label] as const), ...SWITCHES.map((s) => [s.id, s.label] as const), ...Object.entries(MORE)]);
const ORDER = [...NAMES.keys()];

/** What a part is called on the page. */
export const partName = (id: string) => NAMES.get(id) ?? id;
export const byPart = (a: string, b: string) => ORDER.indexOf(a) - ORDER.indexOf(b);
/** What a level of a part lets somebody do. */
export const levelName = (id: string, level = "") => LEVELS.find((l) => l.id === id)?.options.find((o) => o.value === level)?.label ?? "";
