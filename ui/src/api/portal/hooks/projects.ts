import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch, apiFetchRaw, ApiError } from "../client";
import { compareOrdinal } from "@/lib/sortByName";
import type { AttributeCard, AttributeChanges, AttributeGroupView, AttributeView } from "./attributes";

// Projects (#2892): a team's place for a piece of work and everything made
// for it. The server decides every rule: who sees a project (its team, the
// team of a parent, or a persona on either), what each role may change, which
// linked items each reader may open. The page hides the controls a caller
// would be refused, read off their role.

export type ProjectRole = "lead" | "member" | "viewer";
export type ProjectStatus = "active" | "archived";
export type ProjectKind =
  | "site"
  | "application"
  | "automation"
  | "asset"
  | "collection"
  | "resource"
  | "resource_folder"
  | "knowledge_page"
  | "prompt"
  | "connection"
  | "webhook_source"
  | "dataset"
  | "secret";

export interface Project {
  id: string;
  name: string;
  description: string;
  status: ProjectStatus;
  parent_id?: string;
  brief_page_id?: string;
  created_by: string;
  created_at: string;
  updated_at: string;
  page_order?: string[]; // a lead's order of the linked pages, [] for A–Z (#3145)
  pinned_page?: string; // the linked page a lead pinned first (#3145)
}

export interface ProjectSummary extends Project {
  role: ProjectRole | "";
  parent?: string;
  /** What the project holds, as the reader sees it (#3156); absent on a deployment with no attributes. */
  attributes?: AttributeGroupView[];
}

export interface ProjectMember {
  project_id: string;
  email?: string;
  persona?: string;
  role: ProjectRole;
  added_by: string;
  added_at: string;
  /** The persona named is not one the platform has: listed so a Lead removes it (#2988). */
  unknown_persona?: boolean;
}

export interface InheritedMember extends ProjectMember {
  from: string;
  /** The project's name, absent when the reader cannot open it. */
  from_name?: string;
}

export interface ProjectRef {
  id?: string;
  name: string;
  status?: ProjectStatus;
  /** What this project says of the other. */
  label?: string;
  /** What the other says of this one. */
  label_other?: string;
}

export interface ProjectPage {
  id: string;
  title: string;
  summary?: string; // the description Find a page matches too (#3145)
  body?: string;
  parent_page_id?: string;
  updated_by?: string;
  updated_at: string;
  version: number;
}

export interface ProjectItem {
  kind: ProjectKind;
  id: string;
  name: string;
  path?: string;
  facts: Record<string, unknown>;
}

/** A thing the project's work uses, with the work using it (#2996). */
export interface ProjectDependency extends ProjectItem {
  used_by: { kind: ProjectKind; id: string; name?: string }[];
}

/** What the project's work uses and does not link; hidden counts what the reader cannot open. */
export interface ProjectUses {
  unlinked: ProjectDependency[];
  hidden: number;
}

/** Why a stored secret relates to a project (#3158). */
export interface ProjectSecretReason {
  why: "stored" | "variable" | "sign_in" | "sent" | "allowed" | "linked";
  text: string;
  application?: string;
  variable?: string;
  environment?: string;
  connection?: string;
  /** The sub-project the reason comes from, absent for the project itself. */
  project?: string;
  project_name?: string;
}

/** A stored secret the project's work uses, named to a reader who may see its name; it never carries a value. */
export interface ProjectSecret {
  name: string;
  kind: "value" | "totp";
  /** The application the secret belongs to. */
  application?: string;
  /** How many people have stored their own value. */
  people?: number;
  not_stored?: boolean;
  /** Linked to the project itself by an administrator. */
  linked?: boolean;
  description?: string;
  allow_connections: string[];
  allow_personas: string[];
  updated_by?: string;
  updated_at?: string;
  path?: string;
  reasons: ProjectSecretReason[];
}

/** A project's secrets: the ones the reader may see by name, and how many more there are. */
export interface ProjectSecrets {
  named: ProjectSecret[];
  hidden: number;
}

/** One ancestor in the breadcrumb; one the reader cannot open has no name (#2987). */
export interface ProjectCrumb {
  id?: string;
  name?: string;
  open: boolean;
}

/** A sub-project as a parent's Overview lists it (#2987). */
export interface SubProject {
  id: string;
  name: string;
  description: string;
  status: ProjectStatus;
  leads: string[];
  /** What it holds for the attributes shown in lists (#3156). */
  attributes: AttributeView[];
  item_count: number;
  team_size: number;
  sub_projects: number;
  updated_at: string;
}

/** A linked item labelled with the project it is linked to. */
export interface ProjectWorkItem extends ProjectItem {
  project?: string;
  project_name?: string;
}

export interface ProjectView extends Project {
  role: ProjectRole | "";
  admin?: boolean;
  parent?: ProjectRef;
  attributes: AttributeCard;
  team: { own: ProjectMember[]; inherited: InheritedMember[] };
  children: ProjectRef[];
  related: ProjectRef[];
  brief?: ProjectPage;
  items: Partial<Record<ProjectKind, ProjectItem[]>>;
  /** Links the reader cannot open, by kind: counted, never named (#2996). */
  items_hidden?: Partial<Record<ProjectKind, number>>;
  sub_projects?: SubProject[];
  ancestors?: ProjectCrumb[];
  /** Goes with a save, so that it is refused when somebody else saved since. */
  version?: string;
}

const key = ["projects"] as const;

/** send makes a change the server answers with no body (204). */
async function send(path: string, init: RequestInit): Promise<void> {
  const res = await apiFetchRaw(path, {
    ...init,
    headers: {
      "Content-Type": "application/json",
      ...(init.headers as Record<string, string>),
    },
  });
  if (!res.ok) {
    const body = await res.json().catch(() => ({ detail: res.statusText }));
    throw new ApiError(
      res.status,
      body.detail || body.error || res.statusText,
      body,
    );
  }
}
const json = (body: unknown): RequestInit => ({
  body: JSON.stringify(body),
  headers: { "Content-Type": "application/json" },
});

export function useProjects(status: "active" | "archived" | "any" = "active", enabled = true) {
  return useQuery({
    enabled,
    queryKey: [...key, "list", status],
    queryFn: () =>
      apiFetch<{ projects: ProjectSummary[] }>(`/projects?status=${status}`),
  });
}

export function useProject(id: string) {
  return useQuery({
    queryKey: [...key, id],
    queryFn: () => apiFetch<ProjectView>(`/projects/${encodeURIComponent(id)}`),
    enabled: !!id,
  });
}

/** useItemsProjects is each listed item's projects the reader is on, for row tags (#2990). */
export function useItemsProjects(kind: ProjectKind, ids: string[]) {
  const asked = [...new Set(ids)].sort(compareOrdinal).slice(0, 500);
  return useQuery({
    queryKey: [...key, "of-many", kind, asked.join(",")],
    queryFn: () =>
      apiFetch<{ items: Record<string, ProjectRef[]> }>(
        `/item-projects?kind=${kind}&items=${asked.map(encodeURIComponent).join(",")}`,
      ).then((r) => r.items ?? {}),
    enabled: asked.length > 0,
  });
}

/** useProjectCounts is, per project the reader is on, how many items of kind they can open in it, its sub-projects' included when sub is on (#2990). */
export function useProjectCounts(kind: ProjectKind | undefined, sub: boolean) {
  return useQuery({
    queryKey: [...key, "counts", kind, sub],
    queryFn: () =>
      apiFetch<{ counts: Record<string, number> }>(
        `/project-counts?kind=${kind}${sub ? "" : "&sub=0"}`,
      ).then((r) => r.counts ?? {}),
    enabled: !!kind,
  });
}

/** useProjectKindItems is the items of one kind linked to a project, and its sub-projects' when sub is on (#2990). */
export function useProjectKindItems(
  id: string,
  kind: ProjectKind,
  sub: boolean,
) {
  return useQuery({
    queryKey: [...key, id, "kind", kind, sub],
    queryFn: async (): Promise<ProjectWorkItem[]> => {
      const qs = new URLSearchParams({ kind });
      if (sub) qs.set("include_sub_projects", "true");
      const r = await apiFetch<{
        items: Partial<Record<ProjectKind, ProjectWorkItem[]>>;
      }>(`/projects/${encodeURIComponent(id)}/items?${qs}`);
      return r.items[kind] ?? [];
    },
    enabled: !!id && id !== "none",
  });
}

export function useItemProjects(kind: ProjectKind, item: string) {
  return useQuery({
    queryKey: [...key, "of", kind, item],
    queryFn: () =>
      apiFetch<{ projects: ProjectSummary[] }>(
        `/item-projects?kind=${kind}&item=${encodeURIComponent(item)}`,
      ),
    enabled: !!item,
  });
}

/** useProjectMutation sends one change and refreshes every project read. */
function useProjectMutation<V, R>(send: (v: V) => Promise<R>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: send,
    onSuccess: () => qc.invalidateQueries({ queryKey: key }),
  });
}

export interface NewProject {
  name: string;
  description: string;
  parent?: string;
  attributes?: AttributeChanges;
}

export function useCreateProject() {
  return useProjectMutation((p: NewProject) =>
    apiFetch<Project>("/projects", { method: "POST", ...json(p) }),
  );
}

/** useLinkToProject links an item to the project each call names (#2990). */
export function useLinkToProject() {
  return useProjectMutation(
    (l: { project: string; kind: ProjectKind; item: string }) =>
      send(`/projects/${encodeURIComponent(l.project)}/links`, {
        method: "POST",
        ...json({ kind: l.kind, item: l.item }),
      }),
  );
}

