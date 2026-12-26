import { useQuery } from "@tanstack/react-query";
import { apiFetch } from "../client";

// The short list of API catalogs that a connection is set up with. The pages
// of catalogs read apiCatalogs.ts.

export interface APICatalogSummary {
  id: string;
  name: string;
  version?: string;
  display_name: string;
  description?: string;
  created_by?: string;
  created_at?: string;
  updated_at?: string;
  spec_count: number;
  ref_count: number;
}

export function useAPICatalogs() {
  return useQuery({ queryKey: ["api-catalogs", "short"], queryFn: () => apiFetch<APICatalogSummary[]>("/api-catalogs") });
}
