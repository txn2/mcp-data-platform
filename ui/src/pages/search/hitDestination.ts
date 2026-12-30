// Where a search result opens. Every kind of thing the search answers has its
// own home, so one table of destinations serves the search of the whole portal,
// that of Knowledge, and what is found while typing.

import type { SearchHit } from "@/api/portal/types";
import { catalogHref, entityHref } from "@/lib/entityRefs";
import { inApp } from "@/lib/inApp";
import { myCallPath, mySessionPath } from "@/pages/activity/routes";

type Opens = (ref: string) => string | null;

// Connections and tools are administration pages: they open only for the
// administrators who can use them.
const FOR_ADMINS: Record<string, Opens> = {
  tools: (ref) => `/admin/tools?selected=${encodeURIComponent(ref)}`,
  connections: () => "/admin/connections",
};

// A source that is not here has no page of its own. A reference that is not a
// plain id, such as a resource folder's, opens nothing either.
const DESTINATIONS: Record<string, Opens> = {
  projects: (ref) => `/projects/${encodeURIComponent(ref)}`,
  sites: (ref) => `/sites/${encodeURIComponent(ref)}`,
  applications: (ref) => `/applications/${encodeURIComponent(ref)}`,
  collections: (ref) => entityHref("collection", ref),
  assets: (ref) => entityHref("asset", ref),
  prompts: (ref) => entityHref("prompt", ref),
  knowledge_pages: (ref) => entityHref("knowledge_page", ref),
  scripts: (ref) => entityHref("script", ref),
  resources: (ref) => entityHref("resource", ref),
  feedback: () => "/feedback",
  sessions: mySessionPath,
  calls: myCallPath,
  memory: (ref) => `/knowledge/memory/${encodeURIComponent(ref)}`,
  insights: (ref) => `/knowledge/insights/${encodeURIComponent(ref)}`,
  catalog: catalogHref,
  governance: catalogHref,
};

export function hitDestination(hit: Pick<SearchHit, "source" | "ref" | "portal_url">, isAdmin = false): string | null {
  // An item found by its attributes names its own page (#3156).
  // One of another host, such as the public address read through a private one,
  // is opened by what it is.
  const own = inApp(hit.portal_url);
  if (own) return own;
  const opens = DESTINATIONS[hit.source] ?? (isAdmin ? FOR_ADMINS[hit.source] : undefined);
  return opens?.(hit.ref) ?? null;
}
