import { http, HttpResponse } from "msw";

import type { Prompt } from "@/api/admin/types";
import type { Share } from "@/api/portal/types";
import { mockAgo as ago } from "../data/access";
import { MOCK_ME as ME } from "../data/accessPeople";
import { MOCK_CLOSED_FILES, mockInLibrary, mockIsMine, mockPromptStore as store } from "../data/promptStore";
import { mockResources } from "../data/resources";
import { problem } from "./answers";

// The files of a prompt (#1013), who it is shared with, and the search that
// the fields to choose a reference use.

const PORTAL = "/api/v1/portal/prompts";
const find = (id: unknown) => store.prompts.find((p) => p.id === id);

function filesOf(id: unknown) {
  const data = (find(id)?.files ?? []).map((resource_id, position) => {
    const at = { resource_id, position, attached_by: ME };
    if (MOCK_CLOSED_FILES.has(resource_id)) return { ...at, unreadable: true };
    const r = mockResources.resources.find((x) => x.id === resource_id);
    if (!r) return { ...at, broken: true };
    const { display_name, description, path, mime_type, size_bytes, uri, scope, scope_id } = r;
    return { ...at, display_name, description, path, mime_type, size_bytes, uri, scope, scope_id };
  });
  return HttpResponse.json({ data, total: data.length });
}

function attach(id: unknown, resource: string) {
  const p = find(id);
  const r = mockResources.resources.find((x) => x.id === resource);
  if (!p) return problem(404, "This prompt was not found.");
  if (!r) return problem(404, "This file was not found.");
  if (r.scope === "user" && p.scope !== "personal") return problem(409, `“${r.display_name}” is private. Only a prompt that is private too can have it.`);
  if (!p.files.includes(resource)) p.files = [...p.files, resource];
  return filesOf(id);
}

const asOld = (id: string): Prompt | undefined => {
  const p = find(id);
  return p && { id: p.id, name: p.name, display_name: p.display_name, description: p.description, content: p.content, arguments: p.arguments, category: p.category, scope: p.scope, personas: p.personas, tags: p.tags, status: p.status, owner_email: p.owner, source: "shared", enabled: p.enabled, created_at: p.created_at, updated_at: p.updated_at };
};

export const promptFileHandlers = [
  http.get(`${PORTAL}/search`, ({ request }) => {
    const q = (new URL(request.url).searchParams.get("q") ?? "").toLowerCase();
    const found = store.prompts.filter((p) => (mockIsMine(p) || mockInLibrary(p)) && [p.name, p.display_name, p.description, ...p.tags].join(" ").toLowerCase().includes(q));
    const data = found.map((p, i) => ({ prompt: asOld(p.id), score: 1 - i * 0.05 }));
    return HttpResponse.json({ data, total: data.length, limit: 20, offset: 0 });
  }),
  http.get(`${PORTAL}/:id/attachments`, ({ params }) => filesOf(params.id)),
  http.post(`${PORTAL}/:id/attachments`, async ({ params, request }) => attach(params.id, ((await request.json()) as { resource_id: string }).resource_id)),
  http.put(`${PORTAL}/:id/attachments`, async ({ params, request }) => {
    const p = find(params.id);
    if (p) p.files = ((await request.json()) as { resource_ids: string[] }).resource_ids;
    return filesOf(params.id);
  }),
  http.delete(`${PORTAL}/:id/attachments/:resource`, ({ params }) => {
    const p = find(params.id);
    if (p) p.files = p.files.filter((f) => f !== params.resource);
    return HttpResponse.json({ status: "detached" });
  }),
  http.get("/api/v1/portal/resources/:id/prompts", ({ params }) => {
    const data = store.prompts.filter((p) => p.files.includes(String(params.id)) && (mockIsMine(p) || mockInLibrary(p))).map(({ id, name, display_name, scope }) => ({ id, name, display_name, scope }));
    return HttpResponse.json({ data, total: data.length });
  }),
  http.get(`${PORTAL}/:id/shares`, ({ params }) =>
    HttpResponse.json((find(params.id)?.shared_with ?? []).map((email, i): Share => ({ id: `shr-${String(params.id)}-${i}`, asset_id: "", token: "", created_by: ME, shared_with_email: email, permission: "viewer", access_mode: "restricted", revoked: false, access_count: 0, created_at: ago(3) })))),
  http.post(`${PORTAL}/:id/shares`, async ({ params, request }) => {
    const p = find(params.id);
    const { shared_with_email: email, shared_with_persona: persona } = (await request.json()) as Partial<Share>;
    if (p && email) p.shared_with = [...(p.shared_with ?? []), email];
    if (p && persona) p.shared_with_personas = [...(p.shared_with_personas ?? []), persona];
    const share: Share = { id: `shr-${String(params.id)}-${p?.shared_with?.length ?? 0}`, asset_id: "", token: "", created_by: ME, shared_with_email: email, shared_with_persona: persona, permission: "viewer", access_mode: "restricted", revoked: false, access_count: 0, created_at: new Date().toISOString() };
    return HttpResponse.json({ share }, { status: 201 });
  }),
];
