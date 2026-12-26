import { useClearAssetThumbnail } from "@/api/portal/hooks";
import { useMarkHistory } from "@/api/portal/hooks/assetPage";
import { useNames } from "@/api/portal/hooks/names";
import { useItemProjects } from "@/api/portal/hooks/projects";
import type { AssetMarkEvent } from "@/api/portal/types";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { Person } from "@/components/patterns/Person";
import { CardAct, FactCard, FactRow, FactRows } from "@/components/reading/FactCard";
import { Few } from "@/components/reading/Few";
import { LongText } from "@/components/reading/LongText";
import { PictureCard } from "@/components/reading/PictureCard";
import { WhoCard } from "@/components/reading/WhoCard";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { TagList, When } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import { EMPTY_LIST, toAddress } from "@/lib/list";
import { assetSubject } from "@/lib/thumbnailSubject";
import { TRUNCATED_TAG } from "@/lib/truncation";
import { useAuthStore } from "@/stores/auth";
import type { Navigate } from "../parts/AssetsFrame";
import { NamedLinks } from "../parts/NamedLinks";
import { statusWord } from "../parts/words";
import type { AssetDoingHere } from "./Head";
import type { AssetThing } from "./thing";

interface Props {
  thing: AssetThing;
  /** Its public page, where it has one. */
  publicPage?: string;
  onDo: (what: AssetDoingHere) => void;
  onNavigate: Navigate;
}

const ADMIN_PICTURES = "/api/v1/admin/assets";

/** What it is, who can open it, and how it stands. */
export function DetailsTab({ thing, publicPage, onDo, onNavigate }: Props) {
  const { id, asset, admin, mine, can, boss } = thing;
  const sharing = useAuthStore((s) => s.canShare());
  const clear = useClearAssetThumbnail();
  return (
    <>
      <About thing={thing} onDo={onDo} onNavigate={onNavigate} />
      <WhoCard kind="assets" id={id} noun="asset" mine={mine} publicPage={publicPage} onShare={boss && sharing ? () => onDo("share") : undefined} />
      <Standing thing={thing} onDo={onDo} />
      <AttributesCard kind="asset" id={id} onNavigate={onNavigate} />
      {can && <PictureCard subject={assetSubject(asset, admin ? ADMIN_PICTURES : undefined)} again={clear} />}
    </>
  );
}

function About({ thing, onDo, onNavigate }: Omit<Props, "publicPage">) {
  const { id, asset, admin, kind, can, mine } = thing;
  const projects = useItemProjects("asset", id).data?.projects ?? [];
  const tags = asset.tags.filter((t) => t !== TRUNCATED_TAG);
  const collections = asset.collections ?? [];
  const list = (tag: string) => onNavigate(`${thing.base}${toAddress({ ...EMPTY_LIST, filters: { tag: [tag] } })}`);
  return (
    <FactCard title="Description" action={can && <CardAct about="name, description and tags" onClick={() => onDo("about")}>Edit…</CardAct>}>
      <LongText text={asset.description} none="No description yet." />
      {tags.length > 0 ? <TagList tags={tags} onOpen={list} limit={8} /> : <p className="text-muted-foreground">No tags</p>}
      <FactRows>
        <FactRow label="Kind">{kind}</FactRow>
        <FactRow label="Size">{formatBytes(asset.size_bytes)}</FactRow>
        <FactRow label="Owner">{mine ? "You" : <Person email={asset.owner_email} />}</FactRow>
        <FactRow label="Created"><When at={asset.created_at} /></FactRow>
        <FactRow label="Collections"><NamedLinks links={collections.map((c) => ({ ...c, path: `${admin ? "/admin" : ""}/collections/${encodeURIComponent(c.id)}` }))} none="None" onNavigate={onNavigate} /></FactRow>
        <FactRow label="Projects"><NamedLinks links={projects.map((p) => ({ id: p.id, name: p.name, path: `/projects/${encodeURIComponent(p.id)}` }))} none="None" onNavigate={onNavigate} /></FactRow>
      </FactRows>
    </FactCard>
  );
}

const Checked = ({ by }: { by: NonNullable<AssetThing["asset"]["verification"]> }) => (
  <>Version {by.verified_version} by <Person email={by.verified_by} />, <When at={by.verified_at} />{by.expires_at && <>, valid until <When at={by.expires_at} /></>}</>
);

function Standing({ thing, onDo }: Pick<Props, "thing" | "onDo">) {
  const { asset, can, mayVerify } = thing;
  const { status, verification: check } = asset;
  return (
    <FactCard title="Status and verification">
      <FactRows>
        <FactRow label="Status">
          <span className="flex flex-wrap items-center gap-x-2">
            {status ? <Status word={statusWord(status.value)} /> : "No status"}
            {can && <CardAct about="the status" onClick={() => onDo("status")}>Change…</CardAct>}
          </span>
          {status?.note && <p className="text-muted-foreground wrap-anywhere">{status.note}</p>}
        </FactRow>
        <FactRow label="Verified">
          {check ? <Checked by={check} /> : <span className="text-muted-foreground">Not verified</span>}
          {mayVerify && <> <CardAct about="the asset" onClick={() => onDo("verify")}>{check ? "Verify again…" : "Verify…"}</CardAct></>}
          {check?.note && <p className="text-muted-foreground wrap-anywhere">{check.note}</p>}
        </FactRow>
      </FactRows>
      <History id={asset.id} />
    </FactCard>
  );
}

const readers = (to?: string) => (to ? `Readers see version ${to}` : "Readers see the newest version");

const WORDS: Record<AssetMarkEvent["kind"], (e: AssetMarkEvent) => string> = {
  status: (e) => (e.to ? statusWord(e.to) : "No status"),
  verification: (e) => (e.to ? "Verified" : "Verification removed"),
  published: (e) => readers(e.to),
};

/** Every change to its status and its verification: the last two, and the others on asking. */
function History({ id }: { id: string }) {
  const read = useMarkHistory(id);
  const names = useNames((read.data ?? []).map((e) => e.actor));
  if (read.isError) return <NotLoaded small what="The earlier changes" onRetry={() => void read.refetch()} />;
  if (!read.data) return <LoadingRows rows={2} />;
  if (read.data.length === 0) return null;
  return (
    <div className="grid gap-1">
      <h3 className="text-xs font-semibold text-muted-foreground">Status history</h3>
      <Few of={read.data} most={2} keyOf={(e) => `${e.at} ${e.kind} ${e.to ?? ""}`} label="Status history">
        {(e) => (
          <div className="py-1.5">
            <span className="font-medium">{WORDS[e.kind](e)}</span> <span className="text-muted-foreground">by {names[e.actor.toLowerCase()] ?? e.actor}, <When at={e.at} /></span>
            {e.note && <p className="text-muted-foreground wrap-anywhere">{e.note}</p>}
          </div>
        )}
      </Few>
    </div>
  );
}
