import { http, HttpResponse } from "msw";

import type { APICatalogSummary } from "@/api/admin/hooks/catalogs";
import { mockCatalogSeed } from "../data/apiCatalogs";

// The short list of API catalogs that a connection is set up with.
const short = (): APICatalogSummary[] => mockCatalogSeed().map((c) => ({ id: c.id, name: c.name, version: c.version, display_name: c.name, description: c.description, spec_count: c.api_descriptions.length, ref_count: c.connections.length }));

export const catalogHandlers = [http.get("/api/v1/admin/api-catalogs", () => HttpResponse.json(short()))];
