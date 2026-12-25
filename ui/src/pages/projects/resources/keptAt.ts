import type { ListedItem } from "@/api/portal/hooks/projectItems";
import type { UserProfile } from "@/stores/auth";
import { toProject } from "../words";

// Where a file or a folder of Resources is kept, in words and as an address.

const parts = (path: string) => path.split("/").filter(Boolean);

function tabOf(scope: string, id: string, user: UserProfile | null): string {
  if (scope === "global") return "global";
  if (scope !== "user") return id;
  return user && [user.user_id, user.email?.toLowerCase()].includes(id.toLowerCase()) ? "user" : `person:${id}`;
}

function address(scope: string, id: string, folders: string[], user: UserProfile | null): string {
  if (scope === "project") return [toProject(id, "/resources"), ...folders.map(encodeURIComponent)].join("/");
  return ["/resources/lib", tabOf(scope, id, user), ...folders].map((p, i) => (i ? encodeURIComponent(p) : p)).join("/");
}

const library = (scope: string, id: string, mine: boolean) => ({ global: "Global library", user: mine ? "Your library" : "A person’s library", project: "Files of a project" })[scope] ?? `Library of ${id}`;

export function keptAt(i: ListedItem, user: UserProfile | null): { says: string; path: string } {
  const [scope = "global", id = "", path = ""] = [i.facts.scope, i.facts.scope_id, i.facts.path].map((v) => (typeof v === "string" ? v : ""));
  // A folder stands in the one above it.
  const folders = parts(path);
  const above = i.kind === "resource_folder" ? folders.slice(0, -1) : folders;
  return { says: [library(scope, id, tabOf(scope, id, user) === "user"), ...above].join(" › "), path: address(scope, id, folders, user) };
}

/** The address of "persona/<name>/webhooks/orders". */
export function folderAddress(folder: string): string {
  const [scope = "", ...rest] = parts(folder);
  return scope === "global" ? address(scope, "", rest, null) : address(scope, rest[0] ?? "", rest.slice(1), null);
}
