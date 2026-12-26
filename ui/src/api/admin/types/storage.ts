// Storage capacity (#2148), as /api/v1/admin/storage returns it.

/** StoreKind is what a store is. */
export type StoreKind = "database" | "seaweedfs" | "bucket" | "spool";

/** StoreView is one store: used and free, its growth and when it fills. */
export interface StoreView {
  /** The key its history is kept under: database, seaweedfs, bucket:<name>, spool:<replica>. */
  store: string;
  kind: StoreKind;
  name: string;
  used_bytes: number;
  /** Capacity; null where the platform knows none. */
  total_bytes: number | null;
  /** Where a bucket's capacity comes from: its budget, or the SeaweedFS cluster's free space. */
  capacity_from?: "budget" | "seaweedfs";
  free_bytes: number | null;
  percent_used: number | null;
  /** Growth in bytes per day over the last 7 and 30 days; null when the history is too short. */
  rate_7d_bytes_per_day: number | null;
  rate_30d_bytes_per_day: number | null;
  /** Hours of history the store has, and how many each rate needs before it is measured (#2201). */
  history_hours: number;
  rate_7d_min_history_hours: number;
  rate_30d_min_history_hours: number;
  /** The rate the projection uses: the slower growing one. */
  rate_used?: "7d" | "30d";
  days_left: number | null;
  exhaustion_at: string | null;
  /** When it is full by the growth of 7 and of 30 days; null when it does not grow, or was measured for too short a time. */
  full_at_7d: string | null;
  full_at_30d: string | null;
  level?: "warning" | "critical";
}

export interface StorageTable {
  name: string;
  index: boolean;
  bytes: number;
  rows: number;
  /** What is in it, in a few words. */
  holds?: string;
}

export interface StorageBucketUsage {
  bucket: string;
  purpose: string;
  bytes: number;
  objects: number;
  listed_at: string | null;
  /** Missing until the files were compared with the entries for the first time. */
  unused?: number;
  missing?: number;
}

/** A place that could not be read now, with its last numbers. */
export interface StorageUnread {
  store: string;
  kind: StoreKind;
  name: string;
  why: "no_answer" | "not_reporting";
  used_bytes: number;
  total_bytes: number | null;
  at: string;
}

/** What a missing file belongs to. */
export interface StorageEntry {
  kind: "asset" | "resource" | "collection" | "automation" | "site" | "table" | "map";
  id: string;
  name: string;
  part: "content" | "version" | "picture" | "copy";
  version?: number;
  saved_at: string;
  in_trash?: boolean;
}

export interface StorageFile {
  key: string;
  bytes?: number;
  saved_at?: string;
  entry?: StorageEntry;
}

export interface StorageFiles {
  items: StorageFile[];
  total: number;
  all: number;
  page: number;
  per_page: number;
  /** How many there are. Only the first 1,000 can be listed. */
  counted: number;
  counted_at?: string;
}

export interface StorageReconcile {
  purpose: string;
  orphaned: number;
  dangling: number;
  reconciled_at: string;
}

export interface StorageSpool {
  replica: string;
  dir: string;
  bytes: number;
  max_bytes: number;
  fs_total_bytes: number | null;
  fs_free_bytes: number | null;
  reporting: boolean;
  updated_at: string;
}

export interface StorageReport {
  generated_at: string;
  history_days: number;
  stores: StoreView[];
  database: { bytes: number; limit_bytes: number | null; tables: StorageTable[] };
  buckets: StorageBucketUsage[];
  reconciles: StorageReconcile[];
  last_scan: { duration_seconds: number; objects: number; finished_at: string } | null;
  seaweedfs: {
    master_url: string;
    capacity: { total_bytes: number; used_bytes: number; free_bytes: number; servers: number; unreached: string[] };
    error?: string;
  } | null;
  /** The buckets whose endpoint answers as SeaweedFS; empty when none does. */
  seaweedfs_buckets: string[];
  spools: StorageSpool[];
  unread: StorageUnread[];
  deletes_unused: boolean;
  unused_after_hours: number;
}

export interface StoragePoint {
  at: string;
  used_bytes: number;
  total_bytes: number | null;
}

export interface StorageHistory {
  store: string;
  days: number;
  points: StoragePoint[];
}

/** Thresholds are a warning and a critical value; 0 is off. */
export interface Thresholds {
  warning: number;
  critical: number;
}
