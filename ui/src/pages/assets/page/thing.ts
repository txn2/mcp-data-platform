import { useOneAsset, useVersionsOf } from "@/api/portal/hooks/assetPage";
import type { AssetRow } from "@/api/portal/hooks/assetList";
import { useIsFavorite } from "@/api/portal/hooks/library";
import { useWhoCanOpen, type WhoCanOpen } from "@/api/portal/hooks/whoCanOpen";
import type { AssetVersion } from "@/api/portal/types";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { fileKindName } from "@/lib/fileKindName";
import { assetSubject } from "@/lib/thumbnailSubject";
import { useAuthStore } from "@/stores/auth";
import { reachesOthers } from "../parts/who";

export type OneAsset = NonNullable<ReturnType<typeof useOneAsset>["data"]>;

/** The asset of the page, and what this reader may do with it. */
export interface AssetThing {
  id: string;
  /** An administrator reads one of everybody's. */
  admin: boolean;
  asset: OneAsset;
  kind: string;
  mine: boolean;
  /** Its owner, an editor or an administrator. */
  can: boolean;
  /** Its owner or an administrator: they share and delete it. */
  boss: boolean;
  mayVerify: boolean;
  mayUnverify: boolean;
  /** Whether earlier versions are shown to this reader. */
  history: boolean;
  versions?: AssetVersion[];
  versionsFailed: boolean;
  againVersions: () => void;
  starred: boolean;
  who?: WhoCanOpen;
  /** The version readers are kept at, also while it is the newest. */
  pinned?: number;
  /** An application chooses the version, so nobody does here. */
  released: boolean;
  /** The part of the address its other pages go by. */
  base: string;
}

const waitsForPicture = (asset: OneAsset) => assetSubject(asset).behind;

function rightsOf(asset: OneAsset, { admin, isAdmin, me, verifies, history }: { admin: boolean; isAdmin: boolean; me?: string; verifies: boolean; history: boolean }) {
  const mine = admin ? asset.owner_email === me : asset.is_owner !== false;
  const boss = mine || isAdmin;
  const can = boss || asset.share_permission === "editor";
  const mayVerify = isAdmin || verifies;
  const check = asset.verification;
  return { mine, can, boss, mayVerify, mayUnverify: check !== undefined && (mayVerify || check.verified_by === me), history: can || history };
}

/** What a reader may do with it, by who they are to it. */
function useRights(asset: OneAsset | undefined, admin: boolean) {
  const { history, verify_assets: verifies } = usePortalAccess();
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const me = useAuthStore((s) => s.user?.email);
  return asset && rightsOf(asset, { admin, isAdmin, me, verifies, history });
}

export function useAssetThing(id: string, admin: boolean) {
  const read = useOneAsset(id, admin, waitsForPicture);
  const rights = useRights(read.data, admin);
  const versions = useVersionsOf(id, admin, Boolean(rights?.history));
  const starred = useIsFavorite("asset", id, !admin);
  const who = useWhoCanOpen("assets", id, Boolean(read.data)).data;
  const asset = read.data;
  if (!asset || !rights) return { read, thing: undefined };
  const release = asset.released_version ?? 0;
  const thing: AssetThing = {
    id, admin, asset, starred, who, ...rights,
    kind: fileKindName({ contentType: asset.content_type, fileName: asset.name }),
    versions: versions.data,
    versionsFailed: versions.isError,
    againVersions: () => void versions.refetch(),
    pinned: release || asset.published_version || undefined,
    released: release > 0,
    base: admin ? "/admin/assets" : "/assets",
  };
  return { read, thing };
}

/** As the windows over a list of assets know it. */
export function asRow({ asset, kind, mine, can, boss, starred, who }: AssetThing): AssetRow {
  const { provenance: _provenance, collections, ...rest } = asset;
  const people = who ? who.people.filter((p) => !p.owner).length : 0;
  return {
    ...rest,
    collections,
    kind: "",
    kind_label: kind,
    mine,
    permission: boss ? "owner" : can ? "editor" : "viewer",
    may_change: can,
    starred,
    incomplete: false,
    shared: who && reachesOthers(who) ? { people, personas: who.personas.length, signed_in: who.everyone, link: who.link } : undefined,
    projects: [],
    attributes: [],
  };
}
