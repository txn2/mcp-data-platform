import type { AttributeHit } from "./hooks/attributes";
import type { AssetPublication, AssetStatus, AssetVerification } from "./marks";

export type {
  AssetLinks,
  AssetMarkEvent,
  AssetStatus,
  AssetStatusValue,
  AssetVerification,
  LinkedAssetRef,
} from "./marks";

export interface AssetCollectionRef {
  id: string;
  name: string;
}

export interface Asset extends AssetPublication {
  id: string;
  owner_id: string;
  owner_email: string;
  name: string;
  // Optional: the API serializes description with `omitempty`, so an asset
  // with no description omits the field entirely (arrives as undefined).
  description?: string;
  content_type: string;
  s3_bucket: string;
  s3_key: string;
  thumbnail_s3_key?: string;
  // Dark-mode thumbnail variant. Absent for SVG and raster images, which reuse
  // thumbnail_s3_key in both modes.
  thumbnail_dark_s3_key?: string;
  // The asset version each thumbnail was drawn from; below current_version
  // means the image is of an older body. It still serves until the platform's
  // renderer draws the new one (#1431, #1787). Zero means never drawn.
  thumbnail_version: number;
  thumbnail_dark_version: number;
  // The renderer generation that drew the tiles. It goes in the tile's URL: a
  // redraw by a new generation keeps the version, and without it a browser
  // shows the old picture for the hour it is cached (#1789).
  thumbnail_renderer?: number;
  // Why the renderer could not draw this asset's tile, and the version it
  // tried. The failure stands until the document changes or the tile is
  // cleared (#1787).
  thumbnail_failure?: string;
  thumbnail_failed_version?: number;
  // Why no tile is ever drawn for this file ("over_source_limit"), and the
  // bound it is past, which is the deployment's thumbnails.max_source_bytes
  // or large_source_bytes (#2072). Absent while a tile is drawn or pending.
  thumbnail_skipped?: string;
  thumbnail_source_limit?: number;
  size_bytes: number;
  tags: string[];
  /** Carried by a single asset read, bounded to its newest captures (#1623). */
  provenance?: Provenance;
  /** Carried by a listing row in the captures' place (#1623). */
  provenance_summary?: ProvenanceSummary;
  session_id: string;
  current_version: number;
  // How many versions this asset keeps. Absent means the asset has no opinion
  // and inherits the deployment's portal.max_versions; 0 keeps every version;
  // N keeps the newest N. The API serializes it with `omitempty`, so an
  // inheriting asset omits the field entirely.
  max_versions?: number;
  collections?: AssetCollectionRef[];
  created_at: string;
  updated_at: string;
  deleted_at?: string;
  /** How far along the asset is (#2502). Absent: no status. Grants nothing. */
  status?: AssetStatus;
  /** The Verified badge (#2503). Absent: never verified, removed or expired. */
  verification?: AssetVerification;
}

export interface AssetVersion {
  id: string;
  asset_id: string;
  version: number;
  s3_key: string;
  s3_bucket: string;
  content_type: string;
  size_bytes: number;
  created_by: string;
  change_summary: string;
  created_at: string;
  // What the writer recorded about this version (#1848); an export cut at a
  // limit and written anyway records the cut here (#2057).
  metadata?: Record<string, unknown>;
}

export type {
  Provenance,
  ProvenanceCapture,
  ProvenanceCall,
  ProvenanceCallKind,
  ProvenanceOutcome,
  ProvenanceSummary,
  ProvenanceToolCall,
} from "./provenance";
import type { Provenance, ProvenanceSummary } from "./provenance";

export type SharePermission = "viewer" | "editor";

/**
 * Who may open a share link. "restricted" admits only the named recipient (and
 * the sender), "authenticated" any signed-in user, "public" anyone with the
 * link. Shares default to restricted when they name a recipient and to
 * authenticated when they do not; "public" is only ever explicit.
 */
export type ShareAccessMode = "restricted" | "authenticated" | "public";

export interface Share {
  id: string;
  asset_id: string;
  /** The managed resource a share is for (#2258). */
  resource_id?: string;
  token: string;
  created_by: string;
  shared_with_user_id?: string;
  shared_with_email?: string;
  /** The persona the share is addressed to (#2089). */
  shared_with_persona?: string;
  permission: SharePermission;
  access_mode: ShareAccessMode;
  expires_at?: string;
  revoked: boolean;
  access_count: number;
  last_accessed_at?: string;
  created_at: string;
  hide_expiration?: boolean;
  notice_text?: string;
  /** How the share came to exist: explicit, public_link_login, channel_post. */
  origin?: string;
  /**
   * The channel a channel_post share's link was posted to (#2241), as
   * "#general (slack)".
   */
  posted_to?: string;
  /** On an asset: the reader may remove it, as its owner or as the editor who added it (#2940). */
  mine?: boolean;
}

/** What the reader may do about an asset's sharing (#2940). */
export interface AssetSharing {
  /** owner, editor (adds people and groups who can view it) or none. */
  role: "owner" | "editor" | "none";
  /** The owner lets editors add people. */
  editors_share: boolean;
  owner_email: string;
}

/** What removing a share answers; still_opens is what still lets them open the asset (#2947) or collection (#3187). */
export interface RemovedShare {
  status: string;
  still_opens?: string[];
  unchecked?: boolean;
}

/**
 * CreateShareBody is the share-creation request body, identical for assets,
 * collections, and prompts because the server decodes all three with one
 * type. It lives here rather than being restated per hook so the three
 * cannot drift apart.
 *
 * `expires_in` belongs to public links alone: the server requires it for
 * `access_mode: "public"` and refuses it for every other share, because a
 * share that resolves against who the viewer is ends when it is revoked, not
 * on a clock.
 */
export interface CreateShareBody {
  expires_in?: string;
  shared_with_user_id?: string;
  shared_with_email?: string;
  /** Addresses the share to a persona (#2089); exclusive with the person fields. */
  shared_with_persona?: string;
  hide_expiration?: boolean;
  notice_text?: string;
  permission?: SharePermission;
  access_mode?: ShareAccessMode;
  /** Omitted means notify; false shares without sending the recipient email. */
  notify?: boolean;
  /** Plain-text note from the sharer, delivered only in the notification email. */
  message?: string;
}

export interface SharedAsset {
  asset: Asset;
  share_id: string;
  shared_by: string;
  shared_at: string;
  permission: SharePermission;
  /** The persona the item was shared with, when it reached the caller that way (#2089). */
  via_persona?: string;
}

export interface AssetResponse extends Asset {
  share_permission?: SharePermission;
  is_owner: boolean;
}

export interface ShareSummary {
  has_user_share: boolean;
  has_public_link: boolean;
}

export interface PaginatedResponse<T> {
  data: T[];
  total: number;
  limit: number;
  offset: number;
  share_summaries?: Record<string, ShareSummary>;
  /** The caller's permission on each listed row they do not own (#2500). */
  permissions?: Record<string, SharePermission>;
  starred?: string[]; // the ids of this page's rows the caller starred (#3073)
}

/** One value of a facet and how many rows carry it (#2500). */
export interface FacetCount {
  value: string;
  count: number;
}

/** The tags and authors on the assets a scope and its filters cover. */
export interface AssetFacets {
  tags: FacetCount[];
  authors: FacetCount[];
}

/** The authors of the collections a scope covers. */
export interface CollectionFacets {
  authors: FacetCount[];
}

export interface ShareResponse {
  share: Share;
  share_url?: string;
}

// --- Collection types ---

export interface CollectionConfig {
  thumbnail_size?: "large" | "medium" | "small" | "none";
}

export interface Collection {
  id: string;
  owner_id: string;
  owner_email: string;
  name: string;
  description: string;
  thumbnail_s3_key?: string;
  config: CollectionConfig;
  sections: CollectionSection[];
  asset_tags?: string[];
  created_at: string;
  updated_at: string;
  deleted_at?: string;
}

export interface CollectionSection {
  id: string;
  collection_id: string;
  title: string;
  description: string;
  position: number;
  items: CollectionItem[];
  created_at: string;
}

export interface CollectionItem {
  id: string;
  section_id: string;
  asset_id: string;
  position: number;
  asset_name?: string;
  asset_content_type?: string;
  asset_thumbnail_s3_key?: string;
  /** Empty for a content type that stores one capture and serves it in both modes. */
  asset_thumbnail_dark_s3_key?: string;
  /** The asset versions each capture was taken from; the tile URL carries them. */
  asset_thumbnail_version?: number;
  asset_thumbnail_dark_version?: number;
  /** The renderer generation that drew the asset's tiles; the tile URL carries it too. */
  asset_thumbnail_renderer?: number;
  asset_description?: string;
  created_at: string;
}

/** One section of a collection as the add-to-collection picker reads it (#2260). */
export interface SectionSummary {
  id: string;
  title: string;
  item_count: number;
  /** The asset the picker was opened on is already in this section. */
  has_asset: boolean;
}

/** A collection the caller can edit, offered by the add-to-collection picker (#2260). */
export interface CollectionTarget {
  id: string;
  name: string;
  owner_email?: string;
  updated_at: string;
  sections: SectionSummary[];
  /** The caller edits it through a share (or as an administrator) rather than owning it. */
  shared: boolean;
}

/** What adding an asset to a collection wrote (#2260). */
export interface AppendedItem {
  item: CollectionItem;
  section_id: string;
  section_title: string;
}

export interface CollectionResponse extends Collection {
  is_owner: boolean;
  share_permission?: SharePermission;
  /** May change the collection itself: name, description, settings, sections, thumbnail. */
  can_edit: boolean;
  /** Owner authority: delete, share, and read the share list. */
  can_manage: boolean;
}

export interface SharedCollection {
  collection: Collection;
  share_id: string;
  shared_by: string;
  shared_at: string;
  permission: SharePermission;
  /** The persona the item was shared with, when it reached the caller that way (#2089). */
  via_persona?: string;
}

// Activity types (user-scoped audit metrics)
export interface ActivityOverview {
  total_calls: number;
  success_rate: number;
  avg_duration_ms: number;
  unique_users: number;
  unique_tools: number;
  enrichment_rate: number;
  error_count: number;
}

export interface TimeseriesBucket {
  bucket: string;
  count: number;
  success_count: number;
  error_count: number;
  avg_duration_ms: number;
}

export interface BreakdownEntry {
  dimension: string;
  count: number;
  success_rate: number;
  avg_duration_ms: number;
}

// Knowledge types (user-scoped insights)
export interface Insight {
  id: string;
  created_at: string;
  session_id: string;
  captured_by: string;
  persona: string;
  source: string;
  category: string;
  insight_text: string;
  confidence: string;
  entity_urns: string[];
  related_columns: RelatedColumn[];
  suggested_actions: SuggestedAction[];
  status: string;
  reviewed_by?: string;
  reviewed_at?: string;
  review_notes?: string;
  applied_by?: string;
  applied_at?: string;
  changeset_ref?: string;
}

export interface RelatedColumn {
  urn: string;
  column: string;
  relevance: string;
}

export interface SuggestedAction {
  action_type: string;
  target: string;
  detail: string;
  query_sql?: string;
  query_description?: string;
}

export interface InsightStats {
  total_pending: number;
  by_status: Record<string, number>;
  by_category: Record<string, number>;
  by_confidence: Record<string, number>;
}

// Memory types (user-scoped memory records)
export interface MemoryRecord {
  id: string;
  created_at: string;
  updated_at: string;
  created_by: string;
  persona: string;
  dimension: string;
  // sink_class is the #633 lifecycle axis (personal_preference, episodic_event,
  // business_knowledge, operational_rule, schema_entity). It is what the Memory
  // view classifies by; dimension is the legacy axis kept only for back-compat.
  sink_class?: string;
  content: string;
  category: string;
  confidence: string;
  source: string;
  entity_urns: string[];
  related_columns: RelatedColumn[];
  metadata: Record<string, unknown>;
  status: string;
  stale_reason?: string;
  stale_at?: string;
  last_verified?: string;
}

export interface MemoryStats {
  total: number;
  by_dimension: Record<string, number>;
  by_category: Record<string, number>;
  by_status: Record<string, number>;
}

// Search results carry a relevance score alongside the record fields.
export type ScoredMemoryRecord = MemoryRecord & { score: number };
export type ScoredInsight = Insight & { score: number };

// Asset and collection relevance-search results nest the entity under a key
// (matching the Go ScoredAsset / ScoredCollection payloads), mirroring
// ScoredPrompt rather than the flat memory/insight shape.
export interface ScoredAsset {
  asset: Asset;
  score: number;
}
export interface ScoredCollection {
  collection: Collection;
  score: number;
}

// --- Feedback thread types (#601) ---
// Defined in ./feedback, every one of them a type, and re-exported here so
// every portal type is still imported from one place.
export type * from "./feedback";

// --- Known-users directory for the share picker (#614) ---

export interface DirectoryUser {
  email: string;
  first_name?: string;
  last_name?: string;
  confirmed: boolean;
  /** A person outside the organization (#2290). */
  external?: boolean;
}

export interface DirectoryUsersResponse {
  users: DirectoryUser[];
  total: number;
}

// --- Knowledge pages (#633) ---

export interface KnowledgePage {
  id: string;
  slug?: string;
  title: string;
  summary?: string;
  body: string;
  tags: string[];
  created_by?: string;
  created_email?: string;
  updated_by?: string;
  current_version: number;
  /** Shipped with the platform and reconciled at startup; read-only (deleting hides it). */
  builtin?: boolean;
  /** The API catalog whose vendor wrote the page (#2880); also builtin. */
  vendor_catalog?: string;
  /** The vendor's name, else the catalog's id. */
  vendor?: string;
  created_at: string;
  updated_at: string;
  deleted_at?: string;
}

export interface KnowledgePageVersion {
  id: string;
  page_id: string;
  version: number;
  title: string;
  summary?: string;
  body: string;
  tags: string[];
  created_by?: string;
  change_summary?: string;
  created_at: string;
}

export interface KnowledgePageListResponse {
  pages: KnowledgePage[];
  total: number;
}

export interface ScoredKnowledgePage {
  page: KnowledgePage;
  score: number;
}

export interface KnowledgePageVersionsResponse {
  versions: KnowledgePageVersion[];
  total: number;
}

/** Create/update payload for a knowledge page. */
export interface KnowledgePageInput {
  slug?: string;
  title: string;
  summary?: string;
  body?: string;
  tags?: string[];
  change_summary?: string;
  /**
   * Override the create-time duplicate gate (#705). When the content is highly
   * similar to an existing page, create is rejected with the candidates; set this
   * to create a separate page anyway. Ignored on update.
   */
  force_new?: boolean;
}

/** One near-duplicate page surfaced when the create gate blocks (#705). */
export interface KnowledgePageDedupCandidate {
  id: string;
  slug?: string;
  title: string;
  score: number;
}

/** 409 body the create endpoint returns when the dedup gate blocks a near-duplicate. */
export interface KnowledgePageDuplicateResponse {
  duplicate_blocked: boolean;
  candidates: KnowledgePageDedupCandidate[];
  message: string;
}

// --- Unified knowledge search (GET /api/v1/portal/search, #661) ---

// SearchHit is one navigational pointer, shaped as the MCP search tool's hit so the portal and agent surfaces agree.
export interface SearchHit extends AttributeHit {
  text: string;
  source: string;
  ref: string;
  score: number;
  status?: string;
  entity_urns?: string[];
  dimension?: string;
}

// SearchGroup is one source's slice of the balanced display set.
export interface SearchGroup {
  source: string;
  hits: SearchHit[];
}

// SearchCoverage reports, per source, how many records matched vs how many are
// shown, so breadth beyond the display set stays visible. withheld counts the
// matches the caller's persona hid because they belong to connections it is not
// granted (#1108); it separates "nothing matched" from "matches you may not see".
// matched_capped says the source had more matches than the search ranked, so
// matched is a floor rather than a total (#1585); it is rendered as "25+" so a
// reader does not take a bound for the whole of what is there.
export interface SearchCoverage {
  source: string;
  matched: number;
  shown: number;
  matched_capped?: boolean;
  withheld?: number;
}

// SearchResponse is the GET /api/v1/portal/search envelope. withheld_notice is
// the one-line explanation of the coverage withheld counts (how many, why, and
// how to get access); it is present only when something was withheld.
export interface SearchResponse {
  groups: SearchGroup[];
  coverage: SearchCoverage[];
  count: number;
  ranking: string;
  withheld_notice?: string;
}
