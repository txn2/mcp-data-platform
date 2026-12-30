import type { FileRow } from "@/api/portal/hooks/resourceList";
import { useOneFile, useVersionsOfFile } from "@/api/portal/hooks/filePage";
import { resourceFileVersion, type FileVersion } from "@/api/portal/hooks/fileVersions";
import { useSharedResources } from "@/api/resources/shares";
import type { Resource, ResourceVersion } from "@/api/resources/types";
import { fileKindName } from "@/lib/fileKindName";
import { resourceSubject } from "@/lib/thumbnailSubject";
import { useAuthStore } from "@/stores/auth";
import { placeHref, TOP, type FilePlace } from "../files/place";
import { usePlace, type Where } from "../files/where";
import { useMayShare } from "../parts/useMayShare";

/** The file of the page, where it is kept, and what this reader may do with it. */
export interface FileThing {
  id: string;
  /** The part of the address that Resources stands at here. */
  base: string;
  admin: boolean;
  file: Resource;
  kind: string;
  /** The reader uploaded it. */
  mine: boolean;
  /** Its uploader, somebody it is shared with to change, or whoever keeps the folder. */
  can: boolean;
  /** They also move, share and delete it. */
  boss: boolean;
  /** Deletes it. */
  removes: boolean;
  shares: boolean;
  /** The reader has it only because somebody shared it. */
  shared: boolean;
  place: FilePlace;
  where: Where;
  versions?: FileVersion[];
  /** The number of the current version, once it is known. */
  current?: number;
  mostVersions?: number;
  versionsFailed: boolean;
  againVersions: () => void;
}

const waitsForPicture = (file: Resource) => resourceSubject(file).behind;

/** The library and the folder a file is in, as the lists name them. */
function placeOfResource({ scope, scope_id: id, path, uploader_email: by }: Resource, me: { id?: string; email?: string }): FilePlace {
  // Whoever has it only by a share is not told where it is kept.
  if (!scope) return { library: "shared", path: "" };
  if (scope === "global") return { library: "global", path };
  if (scope !== "user") return { library: `${scope}:${id}`, path };
  return { library: id === me.id || id === me.email ? "mine" : `user:${by || id}`, path };
}

/** The server spells an address the way its owner signed in. */
const same = (a?: string, b?: string) => Boolean(a && b) && a!.toLowerCase() === b!.toLowerCase();

const versionOf = (v: ResourceVersion): FileVersion => ({ ...resourceFileVersion(v), ...(v.restored_from !== undefined && !v.change_summary && { change_summary: `Version ${v.restored_from} restored` }) });

function useMe() {
  const id = useAuthStore((s) => s.user?.user_id);
  const email = useAuthStore((s) => s.user?.email);
  return { id, email };
}

const isMine = (file: Resource | undefined, me: { id?: string; email?: string }) => same(file?.uploader_sub, me.id) || same(file?.uploader_email, me.email);

function useVersions(id: string, enabled: boolean) {
  const read = useVersionsOfFile(id, enabled);
  return {
    versions: read.data?.versions.map(versionOf),
    current: read.data?.current,
    mostVersions: read.data?.max_versions,
    versionsFailed: read.isError,
    againVersions: () => void read.refetch(),
  };
}

/** Who moves and shares a file. What a person attached to a project's
 * discussion is theirs to change and delete, and stays where it is unless they
 * write in the project (#3595). */
const keeps = (file: Resource, where: Where, mine: boolean) => where.admin || where.mayAdd || (mine && file.scope !== "project");

export function useFileThing(id: string, base: string) {
  const read = useOneFile(id, waitsForPicture);
  const versions = useVersions(id, Boolean(read.data));
  const me = useMe();
  const sharing = useMayShare();
  const file = read.data;
  const place = file ? placeOfResource(file, me) : TOP;
  const where = usePlace(placeHref(place, { base }), { base });
  const mine = isMine(file, me);
  const share = useSharedResources(Boolean(file) && !mine).data?.find((s) => s.resource.id === id);
  if (!file) return { read, thing: undefined };
  const boss = keeps(file, where, mine);
  const thing: FileThing = {
    id, base, file, mine, boss, place, where,
    removes: boss || mine,
    admin: base.startsWith("/admin"),
    kind: fileKindName({ contentType: file.mime_type, fileName: file.filename }),
    can: boss || mine || share?.permission === "editor",
    shares: boss && sharing,
    shared: place.library === "shared",
    ...versions,
  };
  return { read, thing };
}

/** As the windows over a list of files know it. */
export function asFileRow({ file, place, where, can, boss, removes, current }: FileThing): FileRow {
  return {
    id: file.id,
    name: file.display_name,
    filename: file.filename,
    description: file.description,
    tags: file.tags,
    library: place.library,
    library_name: where.name,
    path: file.path,
    kind: "",
    group: "other",
    content_type: file.mime_type,
    size_bytes: file.size_bytes,
    version: current ?? 0,
    created_at: file.created_at,
    updated_at: file.updated_at,
    uploader_email: file.uploader_email,
    changed_by: file.uploader_email,
    on_site: Boolean(file.on_sites),
    has_thumbnail: Boolean(file.thumbnail_s3_key),
    has_dark_thumbnail: Boolean(file.thumbnail_dark_s3_key),
    new: false,
    may_change: can,
    may_move: boss,
    may_delete: removes,
    projects: [],
    attributes: [],
  };
}
