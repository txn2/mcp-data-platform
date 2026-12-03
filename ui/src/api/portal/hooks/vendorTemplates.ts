// Templates and libraries the vendors of API catalogs publish (#2880): the
// templates a person may copy into an automation of their own, and what an
// automation's vendor libraries say. The shapes mirror
// internal/portal/vendortemplates.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";
import type { FlowEdge, FlowGroup, FlowNode } from "./scriptFlow";
import { scriptsKey } from "./scriptKeys";

export interface VendorTemplateSummary {
  catalog: string;
  vendor: string;
  name: string;
  description: string;
  version: number;
}

export interface VendorTemplateParam {
  name: string;
  type: string;
  description?: string;
  required?: boolean;
  default?: unknown;
  values?: string[];
  ui?: Record<string, unknown>;
}

export interface VendorTemplate extends VendorTemplateSummary {
  source: string;
  params: VendorTemplateParam[];
  flow: { ok: boolean; nodes: FlowNode[]; edges: FlowEdge[]; groups: FlowGroup[] };
  /** The flow nodes that reach outside the template's catalog. */
  outside: string[];
  /** The catalog's trusted connections the caller reaches. */
  connections: string[];
}

export interface VendorLibrary {
  name: string;
  vendor: string;
  version: number;
  latest: number;
  trusted: boolean;
}

const templatesKey = ["vendor-templates"] as const;
const templatePath = (catalog: string, name: string) =>
  `/vendor-templates/${encodeURIComponent(catalog)}/${encodeURIComponent(name)}`;

export function useVendorTemplates() {
  return useQuery({
    queryKey: templatesKey,
    queryFn: () => apiFetch<{ templates: VendorTemplateSummary[] }>("/vendor-templates"),
    select: (d) => d.templates,
  });
}

export function useVendorTemplate(catalog: string, name: string) {
  return useQuery({
    queryKey: [...templatesKey, catalog, name],
    queryFn: () => apiFetch<VendorTemplate>(templatePath(catalog, name)),
    enabled: !!catalog && !!name,
  });
}

export function useUseVendorTemplate() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { catalog: string; template: string; name: string; connection: string }) =>
      apiFetch<{ id: string; name: string; version: number }>(`${templatePath(v.catalog, v.template)}/use`, {
        method: "POST",
        body: JSON.stringify({ name: v.name, connection: v.connection }),
      }),
    onSuccess: () => qc.invalidateQueries({ queryKey: scriptsKey }),
  });
}

export function useVendorLibraries(scriptID: string) {
  return useQuery({
    queryKey: [...templatesKey, "libraries", scriptID],
    queryFn: () => apiFetch<{ libraries: VendorLibrary[] }>(`/scripts/${encodeURIComponent(scriptID)}/vendor-libraries`),
    select: (d) => d.libraries,
    enabled: !!scriptID,
  });
}
