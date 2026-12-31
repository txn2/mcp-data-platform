/**
 * How search indexes a file (#2111): its metadata and contents, its metadata
 * alone, or not at all (listed in its folder, which search finds as one entry).
 */
export type IndexPolicy = "full" | "metadata" | "none";

export interface Resource {
  id: string;
  scope: "global" | "persona" | "user" | "project";
  scope_id?: string;
  /**
   * The slash-separated folder path this resource is filed under inside its
   * library, and the tail of its URI ahead of the filename (#1529). A
   * one-segment path is what every resource carried before folders existed.
   */
  path: string;
  filename: string;
  /**
   * The name the file was given when it was filed (SKILL.md), when it differs
   * from its lowercased address only in case (#3026). A download saves under
   * it. Absent for a file filed before names were recorded.
   */
  original_filename?: string;
  display_name: string;
  description: string;
  mime_type: string;
  size_bytes: number;
  s3_key: string;
  uri: string;
  tags: string[];
  uploader_sub: string;
  uploader_email: string;
  created_at: string;
  updated_at: string;
  // last_read_at is when this resource's content was last served through any
  // surface. Absent means never read since the deployment began auditing reads.
  last_read_at?: string;
  // usage is present only on the detail read, and only when audit is enabled.
  usage?: ResourceUsage;
  // The captured PNGs stored beside the resource's own object, absent until one
  // is taken (#1554). Before them the library drew the original file scaled
  // down, so a non-image had no tile at all and an image cost its full size.
  thumbnail_s3_key?: string;
  thumbnail_dark_s3_key?: string;
  // When each tile was drawn. Older than updated_at means the tile is behind the
  // file it came from, and the platform's renderer draws it again; a resource
  // row carries no version, so this is the comparison.
  thumbnail_captured_at?: string;
  thumbnail_dark_captured_at?: string;
  // The renderer generation that drew the tiles. It goes in the tile's URL: a
  // redraw by a new generation keeps the capture time, and without it a
  // browser shows the old picture for the hour it is cached (#1789).
  thumbnail_renderer?: number;
  // Why the renderer could not draw this file's tile, and the updated_at of the
  // file it tried. The failure stands until the file changes or the tile is
  // cleared (#1787).
  thumbnail_failure?: string;
  thumbnail_failed_at?: string;
  // Why no tile is ever drawn for this file ("over_source_limit"), and the
  // bound it is past, which is the deployment's thumbnails.max_source_bytes
  // or large_source_bytes (#2072). Absent while a tile is drawn or pending.
  thumbnail_skipped?: string;
  thumbnail_source_limit?: number;
  // How search indexes the file, and whether its writer chose that rather than
  // the deployment's rules (#2111). Absent from a server that predates it.
  index_policy?: IndexPolicy;
  index_policy_explicit?: boolean;
  // When sites show the file (#3253): absent is always, and not ending. Who
  // opens it here does not change with them.
  visible_from?: string;
  visible_until?: string;
  // The sites that make a page from the file, present only on the detail read
  // of one that some site does: the ones the reader may see by name, and
  // whether there are others.
  on_sites?: { names: string[]; others: boolean };
}

// ResourceUsage is the audit-derived read activity of a resource. Both counts
// are bounded by the deployment's audit retention window.
export interface ResourceUsage {
  reads_30d: number;
  reads_90d: number;
  by_surface_30d?: Record<string, number>;
  last_read_at?: string;
}

// ResourceVersion is one recorded content revision. Filename is absent because
// every version of a resource shares the resource's filename: revising content
// keeps the URI, and the URI embeds the filename.
export interface ResourceVersion {
  resource_id: string;
  version: number;
  mime_type: string;
  size_bytes: number;
  s3_key: string;
  uploader_sub: string;
  uploader_email: string;
  restored_from?: number;
  // change_summary says why the content changed, for a revision the platform
  // wrote on the uploader's behalf. Absent for a revision somebody uploaded.
  change_summary?: string;
  // content_sha256 is the SHA-256 of the revision's bytes, which is how an
  // upload of the same file again is recognized and skipped (#1862). Absent on
  // a revision recorded before the platform kept it.
  content_sha256?: string;
  // What the writer recorded about this version's content: an export cut at a
  // limit and written anyway records the cut here (#2057).
  metadata?: Record<string, unknown>;
  created_at: string;
}

export interface ResourceVersionListResponse {
  versions: ResourceVersion[];
  // current is the version number the resource head currently serves.
  current: number;
  max_versions: number;
}

// Folder is one folder and how much it holds. A folder exists because it was
// created or because a resource was filed under it, and it stays when its last
// file leaves (#1872). The server reports it: deriving it in the browser from a
// page of the listing could only ever report what had arrived, which is what
// "25+" on a folder row used to mean (#1555).
export interface Folder {
  path: string;
  // count is the resources filed at this path and beneath it, at every depth.
  count: number;
  // updated_at is the latest change beneath the folder.
  updated_at?: string;
  // subfolders is how many folders are directly inside this one, on a level
  // read (useFolderLevel, #2837); absent on the whole-tree read.
  subfolders?: number;
  // bytes is the size of the files beneath the folder at every depth, added
  // up, on a level read (#3153).
  bytes?: number;
}

// Person is one person's resources, as the administrator's People folder
// lists them (#1872). scope_id keys the folder; email names it where known.
export interface Person {
  scope_id: string;
  email: string;
  count: number;
}

export interface PeopleResponse {
  people: Person[];
}

/** One external person's own folder, which External files reaches (#2290). */
export interface ExternalFolder {
  scope_id: string;
  email: string;
  name?: string;
  persona: string;
  persona_display_name?: string;
}

export interface ExternalFoldersResponse {
  folders: ExternalFolder[];
  /** Whether the caller also changes what is in them. */
  manage: boolean;
}

// ResourceSort is the order the listing asks the server for. A folder is paged,
// so a column header sorts on the server or it sorts only what has arrived.
export type ResourceSort =
  | "updated"
  | "updated_asc"
  | "last_read"
  | "name"
  | "name_desc"
  | "size"
  | "size_desc";

// FacetsResponse is what a library holds, for the controls that narrow it: its
// folders with exact counts, and every tag its resources carry. One request,
// because a page needs both to draw a tree and a tag filter.
export interface FacetsResponse {
  folders: Folder[];
  tags: string[];
}

export interface ResourceListResponse {
  resources: Resource[];
  total: number;
}

export interface ResourceUpdate {
  display_name?: string;
  description?: string;
  tags?: string[];
  // path refiles the resource in another folder of its library. Like scope it is
  // not metadata: the folder path is half of the resource's URI, so the server
  // rewrites the address and records the one it vacated (#1528).
  path?: string;
  // scope and scope_id move the resource to another library (#1502). They are
  // sent together, and only when the library is actually changing: the server
  // rewrites the canonical URI on a move and records the old one as an alias, so
  // this is not a field to echo back unchanged.
  scope?: "global" | "persona" | "user" | "project";
  scope_id?: string;
  // index changes how search indexes the file; the server lowers it to the
  // deployment's ceiling for the folder and records it as chosen (#2111).
  index?: IndexPolicy;
  // visible_from and visible_until are when sites show the file: an instant
  // with its zone, or "" to clear it (#3253).
  visible_from?: string;
  visible_until?: string;
  // content_type changes the type the file is served as, without new content;
  // the server checks it against the file's bytes and name (#3025).
  content_type?: string;
}

// FolderMoveEntry is one resource a folder move carried.
export interface FolderMoveEntry {
  id: string;
  path: string;
  uri: string;
  from_uri: string;
}

// FolderMovePlan is what a folder move does, or with dry_run would do (#3570):
// what it carries, what stands in its way, and who can open the files. The
// whole move is one transaction, so a completed one lists every file in moved.
export interface FolderMovePlan {
  from: string;
  to: string;
  files: number;
  size_bytes: number;
  folders: number;
  // conflicts are the first names already taken at the target; name is empty
  // for a file the caller cannot open. conflict_count is all of them.
  conflicts: { uri: string; name?: string }[];
  conflict_count: number;
  // sites serve files of the folder and stop when it moves: the ones the
  // caller can open by name, the others by count.
  sites: { names: string[]; others?: number };
  // confirm is what the move passes back once somebody accepts that; empty
  // when no site serves the folder.
  confirm?: string;
  readers_now: string;
  readers_after: string;
  moved: FolderMoveEntry[];
}

// FolderTooLarge comes with the refusal of a folder that holds more files than
// one move carries (#3730): what can be moved instead.
export interface FolderTooLarge {
  files: number;
  limit: number;
  // direct are the files in the folder itself, which move by selecting them,
  // at_once at a time.
  direct: number;
  at_once: number;
  folders: { path: string; files: number }[];
  more_folders?: number;
}

// FolderMoveRequest names a folder in one library and where it goes; without
// to_scope it stays in its own.
export interface FolderMoveRequest {
  scope: string;
  scope_id?: string;
  from: string;
  to: string;
  to_scope?: string;
  to_scope_id?: string;
  dry_run?: boolean;
  confirm?: string;
}
