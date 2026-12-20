import { useQuery } from "@tanstack/react-query";
import { apiFetch } from "../client";
import { apiFetch as adminFetch } from "@/api/admin/client";
import type { SecretList } from "@/api/admin/types";
import { resourceFetch } from "@/api/resources/client";
import type { ResourceListResponse } from "@/api/resources/types";
import type { Asset, Collection, KnowledgePage, PaginatedResponse } from "../types";
import { fetchApplications } from "./applications";
import type { ProjectItem, ProjectKind } from "./projects";
import type { ScoredPrompt } from "./prompts";
import type { ScriptListResponse } from "./scriptListFilter";
import type { SiteList } from "./sites";

// Link existing is one search across every kind a project links (#2988). Each
// kind is read through the route its own page lists it with, so what is
// offered is what the person can already open, and nothing asks for an id.

/** Candidate is one thing Link existing offers: what it is, whose, and where. */
export interface Candidate {
  kind: ProjectKind;
  id: string;
  name: string;
  detail: string;
}

const LIMIT = 8;

type Finder = (q: string) => Promise<Candidate[]>;

const join = (...parts: (string | undefined)[]) => parts.filter(Boolean).join(" · ");
const has = (q: string, ...texts: (string | undefined)[]) => texts.some((t) => t?.toLowerCase().includes(q.toLowerCase()));

/** FINDERS reads each kind for the text typed. */
export const FINDERS: Partial<Record<ProjectKind, Finder>> = {
  asset: async (q) => {
    const r = await apiFetch<PaginatedResponse<{ asset: Asset }>>(`/assets/search?${new URLSearchParams({ q, limit: String(LIMIT), scope: "all" })}`);
    return r.data.map(({ asset: a }) => ({ kind: "asset", id: a.id, name: a.name, detail: join("Asset", a.content_type, a.owner_email) }));
  },
  collection: async (q) => {
    const r = await apiFetch<PaginatedResponse<{ collection: Collection }>>(`/collections/search?${new URLSearchParams({ q, limit: String(LIMIT) })}`);
    return r.data.map(({ collection: c }) => ({ kind: "collection", id: c.id, name: c.name, detail: join("Collection", c.owner_email) }));
  },
  site: async (q) => {
    const r = await apiFetch<SiteList>(`/sites?${new URLSearchParams({ q, limit: String(LIMIT) })}`);
    return r.sites.map((st) => ({ kind: "site", id: st.name, name: st.name, detail: join("Site", st.owner_email) }));
  },
  application: async (q) => {
    const r = await fetchApplications();
    return r.applications
      .filter((a) => has(q, a.name, a.description))
      .slice(0, LIMIT)
      .map((a) => ({ kind: "application", id: a.name, name: a.name, detail: join("Application", a.owner_email) }));
  },
  automation: async (q) => {
    const r = await apiFetch<ScriptListResponse>(`/scripts?${new URLSearchParams({ search: q })}`);
    return r.data.slice(0, LIMIT).map(({ script: s }) => ({ kind: "automation", id: s.id, name: s.display_name || s.name, detail: join("Automation", s.owner_email) }));
  },
  resource: async (q) => {
    const r = await resourceFetch<ResourceListResponse>(`?${new URLSearchParams({ q, limit: String(LIMIT) })}`);
    return r.resources.map((res) => ({
      kind: "resource",
      id: res.id,
      name: res.display_name || res.filename,
      detail: join("Resource", res.uploader_email, res.path ? `in ${res.path}` : undefined),
    }));
  },
  knowledge_page: async (q) => {
    const r = await apiFetch<{ page: KnowledgePage }[]>(`/knowledge-pages/search?${new URLSearchParams({ q, limit: String(LIMIT) })}`);
    return r.map(({ page: p }) => ({ kind: "knowledge_page", id: p.id, name: p.title, detail: "Knowledge page" }));
  },
  prompt: async (q) => {
    const r = await apiFetch<PaginatedResponse<ScoredPrompt>>(`/prompts/search?${new URLSearchParams({ q, limit: String(LIMIT) })}`);
    return r.data.map(({ prompt: p }) => ({ kind: "prompt", id: p.id, name: p.display_name || p.name, detail: join("Prompt", p.description) }));
  },
  dataset: async (q) => {
    const r = await apiFetch<{ results: { reference: string; connection: string; path: string; name: string; description?: string }[] }>(
      `/catalog/datasets?${new URLSearchParams({ q, limit: String(LIMIT) })}`,
    );
    return (r.results ?? []).map((d) => ({ kind: "dataset", id: d.reference, name: d.path || d.name, detail: join(d.connection, d.description) }));
  },
  webhook_source: async (q) => {
    const r = await apiFetch<{ sources: ProjectItem[] }>("/project-webhook-sources");
    return (r.sources ?? [])
      .filter((s) => has(q, s.name))
      .slice(0, LIMIT)
      .map((s) => ({ kind: "webhook_source", id: s.id, name: s.name, detail: join("Webhook source", String(s.facts.input ?? "")) }));
  },
  secret: async (q) => {
    const r = await adminFetch<SecretList>("/secrets");
    return r.secrets
      .filter((s) => has(q, s.name, s.description))
      .slice(0, LIMIT)
      .map((s) => ({ kind: "secret", id: s.name, name: s.name, detail: s.description || "Secret" }));
  },
  connection: async (q) => {
    const r = await apiFetch<{ connections: ProjectItem[] }>("/project-connections");
    return r.connections
      .filter((c) => has(q, c.name, String(c.facts.description ?? ""), String(c.facts.kind ?? "")))
      .slice(0, LIMIT)
      .map((c) => ({ kind: "connection", id: c.id, name: c.name, detail: join("Connection", String(c.facts.kind ?? "")) }));
  },
};

/** findCandidates is every kind's matches, a kind that fails to answer adding none. Only an administrator's search asks for secrets (#3158). */
export async function findCandidates(q: string, kind?: ProjectKind, admin = false): Promise<Candidate[]> {
  const kinds = kind ? [kind] : (Object.keys(FINDERS) as ProjectKind[]).filter((k) => admin || k !== "secret");
  const answers = await Promise.allSettled(kinds.map((k) => FINDERS[k]!(q)));
  return answers.flatMap((a) => (a.status === "fulfilled" ? a.value : []));
}

/** useLinkCandidates searches for q once it is typed. */
export function useLinkCandidates(q: string, kind?: ProjectKind, admin = false) {
  const text = q.trim();
  return useQuery({
    queryKey: ["projects", "candidates", text, kind ?? "all", admin],
    queryFn: () => findCandidates(text, kind, admin),
    enabled: text.length > 0,
  });
}

/** useProjectConnections is the names of the connections the person sees, for a connection attribute (#3156). */
export function useProjectConnections() {
  return useQuery({
    queryKey: ["projects", "connections"],
    queryFn: () => apiFetch<{ connections: ProjectItem[] }>("/project-connections").then((r) => [...new Set(r.connections.map((c) => c.name))]),
  });
}
