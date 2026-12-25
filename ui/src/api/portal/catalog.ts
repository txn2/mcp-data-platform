// Platform catalog API (#1921): typed hooks over the portal catalog routes at
// /api/v1/portal/catalog/*. Reading takes the persona's fetch grant and writing
// its apply_knowledge grant; the routes enforce both, and each read says
// whether the caller may write, so a page never decides that on its own.

// --- types (mirror pkg/catalog and internal/httpserver/catalogapi) ---

export type DefinitionKind =
  | "glossary_term"
  | "glossary_node"
  | "tag"
  | "domain"
  | "data_product";

export type AspectName =
  | "description"
  | "tags"
  | "glossary_terms"
  | "owners"
  | "domain"
  | "custom_properties"
  | "structured_properties"
  | "documentation_links"
  | "curated_queries"
  | "incidents"
  | "context_documents";

export interface Owner {
  owner: string;
  type?: string;
}

export interface DocLink {
  url: string;
  description?: string;
}

export interface CuratedQuery {
  name: string;
  sql: string;
  description?: string;
}

export interface Incident {
  id: string;
  type?: string;
  title: string;
  description?: string;
  state: string;
  resolution?: string;
}

export interface ContextDocument {
  id: string;
  title: string;
  content: string;
  content_type?: string;
  category?: string;
}

/** Aspects is the curation written on a dataset, column or definition. Tags
 * are tag names; glossary terms and the domain are mcp: references. */
export interface Aspects {
  description?: string;
  tags?: string[];
  glossary_terms?: string[];
  owners?: Owner[];
  domain?: string;
  custom_properties?: Record<string, string>;
  structured_properties?: Record<string, unknown[]>;
  documentation_links?: DocLink[];
  curated_queries?: CuratedQuery[];
  incidents?: Incident[];
  context_documents?: ContextDocument[];
}

export interface DatasetSummary {
  reference: string;
  connection_kind: string;
  connection: string;
  path: string;
  name: string;
  type: string;
  description?: string;
  tags?: string[];
  domain?: string;
}

export interface Column {
  name: string;
  data_type?: string;
  ordinal: number;
  nullable: boolean;
  aspects: Aspects;
}

export interface Hop {
  source: string;
  target: string;
  writer_kind: string;
  writer_ref?: string;
  written_by?: string;
  written_at: string;
  depth: number;
}

export interface Dataset {
  id: string;
  reference: string;
  name: string;
  type: string;
  schema_resource_id?: string;
  schema_document?: string;
  columns: Column[];
  aspects: Aspects;
  removed_at?: string;
  /** The table's live entry, for a retired one, when the reader can reach it. */
  live_reference?: string;
  created_at: string;
  updated_at: string;
  upstream: Hop[];
  downstream: Hop[];
  /** names maps each glossary term and domain reference to its display name. */
  names: Record<string, string>;
  writable: boolean;
}

export interface BrowseEntry {
  name: string;
  reference: string;
  /** How many datasets a path group holds; zero for a dataset. */
  datasets: number;
  type?: string;
}

export interface DefinitionSummary {
  reference: string;
  kind: DefinitionKind;
  slug: string;
  name: string;
  description?: string;
  parent?: string;
  /** How many entries sit directly under a glossary node. */
  children: number;
}

export interface Use {
  reference: string;
  dataset: string;
  name: string;
  column?: string;
  connection: string;
}

export interface Definition {
  id: string;
  reference: string;
  kind: DefinitionKind;
  slug: string;
  name: string;
  parent?: string;
  aspects: Aspects;
  created_at: string;
  updated_at: string;
}

export interface DefinitionView extends Definition {
  children: DefinitionSummary[];
  uses: Use[];
  uses_withheld: number;
  /** More datasets and columns carry it than are listed. */
  more_uses: boolean;
  writable: boolean;
}

export interface Change {
  id: string;
  reference: string;
  aspect: AspectName;
  version: number;
  previous?: unknown;
  value?: unknown;
  written_by: string;
  written_at: string;
  reverts?: string;
}

export interface SchemaDocument {
  id: string;
  reference: string;
  connection_kind: string;
  connection: string;
  filename: string;
  mime_type: string;
  size_bytes: number;
  version: number;
  updated_at: string;
  content: string;
}

/** MIN_SEARCH_LEN is the shortest text a search is sent for. */
export const MIN_SEARCH_LEN = 2;
