// An asset's status, Verified badge and links (#2502, #2503, #2432): the
// shapes the asset routes and the status, verification and links routes carry.

/** The statuses an asset may carry (#2502). */
export type AssetStatusValue = "draft" | "published" | "deprecated";

/** An asset's status, with who set it and when. */
export interface AssetStatus {
  value: AssetStatusValue;
  /** Shown with the status; a deprecated asset shows it to every reader. */
  note?: string;
  /** The id of the asset to use in its place. */
  replaced_by?: string;
  set_by: string;
  set_at: string;
}

/** An asset's Verified badge (#2503). */
export interface AssetVerification {
  verified_by: string;
  verified_at: string;
  /** The version that was checked. */
  verified_version: number;
  note?: string;
  /** When the badge is removed; absent never expires. */
  expires_at?: string;
  /** A version newer than the verified one exists. */
  changed_since_verified: boolean;
}

/** Which version of an asset its readers are served (#2411, #2510). */
export interface AssetPublication {
  /**
   * The version an application's current release pins (#2411); absent for
   * none. Served to everyone, and it switches the Published version menu off.
   */
  released_version?: number;
  /**
   * The version readers are served while the owner and editors work on newer
   * ones (#2510); absent when none is pinned. A reader's read reports it as
   * its current_version, so to them it is the newest there is.
   */
  published_version?: number;
}

/**
 * One recorded change to an asset's status, verification or published
 * version (#2510: from and to are version numbers, to absent when pinning
 * stopped).
 */
export interface AssetMarkEvent {
  kind: "status" | "verification" | "published";
  from?: string;
  to?: string;
  note?: string;
  actor: string;
  at: string;
}

/** An asset in a Linked from list (#2432). */
export interface LinkedAssetRef {
  id: string;
  name: string;
  content_type: string;
}

/**
 * What an asset's current content links to (asset ids), and the assets
 * linking to it that the caller can open (#2432).
 */
export interface AssetLinks {
  links: string[];
  linked_from: LinkedAssetRef[];
}
