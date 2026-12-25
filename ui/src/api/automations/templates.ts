import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "../portal/client";
import type { FlowGraph, StepWords } from "./flow";
import { again, AUTOMATIONS, LIST, post } from "./keys";
import type { Param } from "./one";
import type { Created } from "./list";

// The finished scripts that vendors of connected systems offer (#3423).

export interface TemplateSummary {
  catalog: string;
  name: string;
  description: string;
  vendor: string;
  version: number;
}

export interface Template extends TemplateSummary {
  /** The systems its steps use, and what they do there. */
  systems: { name: string; description?: string; steps?: string[]; cannot_use?: boolean }[];
  /** The connections it could use, when there is more than one. */
  choices?: { name: string; description?: string }[];
  connections: string[];
  /** What it reaches outside of the vendor's own system. */
  outside?: string[];
  params: Param[];
  source: string;
  flow?: FlowGraph;
  step_names?: Record<string, StepWords>;
}

const TEMPLATES = [...AUTOMATIONS, "templates"] as const;

export const templatesQuery = queryOptions({
  queryKey: TEMPLATES,
  queryFn: () => apiFetch<{ templates: TemplateSummary[] }>("/vendor-templates"),
  staleTime: 60_000,
});

const pathOf = (catalog: string, name: string) => `/vendor-templates/${encodeURIComponent(catalog)}/${encodeURIComponent(name)}`;

export const useTemplate = (catalog: string, name: string) =>
  useQuery({ queryKey: [...TEMPLATES, catalog, name], queryFn: () => apiFetch<Template>(pathOf(catalog, name)), retry: (n, err) => (err as { status?: number }).status !== 404 && n < 2 });

/** Makes an automation of one's own from it. */
export function useTemplateCopy(catalog: string, name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (asked: { display_name: string; /** In code. Empty: made of the other one. */ name?: string; connection?: string }) => post<Created>(`${pathOf(catalog, name)}/use`, asked),
    onSuccess: () => again(qc, LIST),
  });
}
