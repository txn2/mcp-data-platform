import { useState } from "react";
import { FolderOpen, FolderPlus, Link, Pencil, Search, Share2, Trash2, UserRound } from "lucide-react";

import { authHeaders } from "@/api/portal/client";
import { useCollectionList, useCollectionPage, usePlacedAssets, useStarCollection, type CollectionPageAnswer, type PlacedAsset } from "@/api/portal/hooks/collectionList";
import { useName } from "@/api/portal/hooks/names";
import { contentUrlOf } from "@/components/AssetPreviewBody";
import { FeedbackButton } from "@/components/feedback/FeedbackButton";
import { MarkReadAbout } from "@/components/feedback/MarkReadAbout";
import { RecordOpen } from "@/components/library/RecordOpen";
import { AddToProjectDialog } from "@/components/projects/AddToProjectDialog";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SharedPageLink } from "@/components/share/SharedPageLink";
import { ShareDialog } from "@/components/ShareDialog";
import { useStandaloneDownload } from "@/components/StandaloneDownload";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { DetailPage } from "@/components/ui/detail";
import { NotLoaded, Say } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { EMPTY_LIST } from "@/lib/list";
import { useDebounced } from "@/lib/useDebounced";
import { plural } from "@/lib/values";
import { NoAccess } from "@/pages/gate/ItemNoAccess";
import { useAuthStore } from "@/stores/auth";
import { QuickLook } from "../list/QuickLook";
import type { Navigate } from "../parts/AssetsFrame";
import { ChangeOwner } from "../parts/ChangeOwner";
import { ChoiceMenu } from "../parts/ChoiceMenu";
import { StarButton } from "../parts/StarButton";
import { sayWho } from "../parts/who";
import type { CardActs } from "./AssetCard";
import { CollectionFacts, goToSection } from "./CollectionFacts";
import { ToTrash } from "./CollectionWindows";
import { Cards, Section, Waiting, Written } from "./Sections";
import { SIZES, sizeOf, titleOf, type PictureSize } from "./sizes";

const SEARCHED_FROM = 12;
const MANY_SECTIONS = 12;

interface Props {
  id: string;
  /** An administrator reads one of everybody's. */
  admin?: boolean;
  onNavigate: Navigate;
}

const listOf = (admin: boolean) => (admin ? { label: "Collections of everyone", path: "/admin/collections" } : { label: "Collections", path: "/collections" });

/** A collection as its readers see it (#3361). */
export function CollectionPage({ id, admin = false, onNavigate }: Props) {
  const read = useCollectionPage(id);
  const { label, path } = listOf(admin);
  const crumbs = [{ label, onOpen: () => onNavigate(path) }];
  if (read.data) return <Shown key={id} page={read.data} {...{ admin, crumbs, path, onNavigate }} />;
  const status = (read.error as { status?: number } | null)?.status;
  if (status === 404 || status === 403) return <NoAccess type="collection" id={id} onNavigate={onNavigate} />;
  return <DetailPage crumbs={crumbs} name="Collection" word="collection" load={read.isError ? "failed" : "loading"} onAgain={() => void read.refetch()} />;
}

const useOwner = (page: CollectionPageAnswer) => useName(page.mine ? undefined : page.owner_email) || page.owner_email;

function Owner({ page }: { page: CollectionPageAnswer }) {
  const owner = useOwner(page);
  return <>{page.mine ? "Yours" : owner}</>;
}

function Line({ page, admin }: { page: CollectionPageAnswer; admin: boolean }) {
  const owner = useOwner(page);
  const reach = page.mine ? sayWho(page.who, true) : admin ? `Owner: ${owner}` : `${owner} shared this collection with you${page.can_edit ? ". You can edit it" : ""}`;
  return <p>{plural(page.assets, "asset")}{page.sections.length > 1 && ` in ${plural(page.sections.length, "section")}`} · Changed <When at={page.updated_at} /> · {reach}</p>;
}

type Doing = "share" | "trash" | "project" | "owner" | null;

function Actions({ page, admin, path, onDo, onNavigate }: { page: CollectionPageAnswer; admin: boolean; path: string; onDo: (what: Doing) => void; onNavigate: Navigate }) {
  const sharing = useAuthStore((s) => s.canShare());
  const here = `${path}/${encodeURIComponent(page.id)}`;
  return (
    <>
      <SharedPageLink />
      {page.can_edit && <Button type="button" variant="outline" onClick={() => onNavigate(`${here}/edit`)}><Pencil aria-hidden />Edit</Button>}
      {page.can_manage && sharing && <Button type="button" variant="outline" onClick={() => onDo("share")}><Share2 aria-hidden />Share</Button>}
      <FeedbackButton target={{ type: "collection", id: page.id }} canModerate={page.can_edit} />
      <ActionMenu
        label="More for this collection"
        groups={[
          [{ id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(here)) }, { id: "project", label: "Add to a project…", icon: FolderPlus, onSelect: () => onDo("project") }],
          admin ? [{ id: "owner", label: "Change the owner…", icon: UserRound, onSelect: () => onDo("owner") }] : [],
        ]}
        destructive={page.can_manage ? [{ id: "trash", label: "Move to Trash…", icon: Trash2, onSelect: () => onDo("trash") }] : []}
      />
    </>
  );
}

/** The star of one collection stands in the list's answer, not in the page's. */
function useStarred(id: string, name: string) {
  const list = useCollectionList({ ...EMPTY_LIST, q: name.slice(0, 200), filters: { starred: ["yes"] } });
  return list.rows.some((c) => c.id === id);
}

function Star({ page }: { page: CollectionPageAnswer }) {
  const starred = useStarred(page.id, page.name);
  const star = useStarCollection();
  return <StarButton noun="collection" starred={starred} onStar={(on, options) => star.mutate({ id: page.id, on }, options)} />;
}

function Shown({ page, admin, crumbs, path, onNavigate }: { page: CollectionPageAnswer; crumbs: { label: string; onOpen: () => void }[]; admin: boolean; path: string; onNavigate: Navigate }) {
  const [doing, setDoing] = useState<Doing>(null);
  const close = () => setDoing(null);
  const asked = { id: page.id, name: page.name, assets: page.assets, mine: page.mine, owner_email: page.owner_email, shared: { people: page.who.people.length - 1, personas: page.who.personas.length, signed_in: page.who.everyone, link: page.who.link } };
  return (
    <>
      {!admin && <RecordOpen kind="collection" id={page.id} />}
      <MarkReadAbout id={page.id} />
      <DetailPage
        crumbs={crumbs}
        name={page.name}
        word="collection"
        marks={<Star page={page} />}
        line={<Line page={page} admin={admin} />}
        actions={<Actions {...{ page, admin, path, onNavigate }} onDo={setDoing} />}
        about={page.description && <Written text={page.description} most={900} whole="Show the whole introduction" />}
        facts={<CollectionFacts page={page} admin={admin} onOwner={() => setDoing("owner")} onNavigate={onNavigate} />}
        mainFact={<Owner page={page} />}
      >
        <Inside page={page} path={path} onNavigate={onNavigate} />
      </DetailPage>
      {doing === "share" && <ShareDialog open target={{ type: "collection", id: page.id, name: page.name, ownerEmail: page.owner_email }} onOpenChange={(open) => { if (!open) close(); }} />}
      {doing === "project" && <AddToProjectDialog kind="collection" items={[{ id: page.id, name: page.name }]} onClose={close} onNavigate={onNavigate} />}
      {doing === "trash" && <ToTrash items={[asked]} admin={admin} onClose={close} onDone={() => { close(); onNavigate(path); }} />}
      {doing === "owner" && <ChangeOwner kind="collection" items={[asked]} onClose={close} onDone={close} />}
    </>
  );
}

/** The first of its assets, and whether that is all of them. */
function useFirst(page: CollectionPageAnswer) {
  const read = usePlacedAssets(page.id, {}, page.assets > 0);
  const [answer] = read.data?.pages ?? [];
  return { read, loaded: answer?.items, whole: answer !== undefined && answer.total <= answer.items.length };
}

/** The assets in their sections, and the ways to find one and to look at them. */
function Inside({ page, path, onNavigate }: { page: CollectionPageAnswer; path: string; onNavigate: Navigate }) {
  const [typed, setTyped] = useState("");
  const [size, setSize] = useState<PictureSize>(sizeOf(page.config.thumbnail_size));
  const [look, setLook] = useState<{ id: string; among: PlacedAsset[] } | null>(null);
  const download = useStandaloneDownload(authHeaders);
  const q = useDebounced(typed.trim(), 250);
  const { read, loaded, whole } = useFirst(page);
  const again = () => void read.refetch();
  const pathOf = (asset: string) => `${path}/${encodeURIComponent(page.id)}/assets/${encodeURIComponent(asset)}`;
  // The preview goes on through the whole collection, or through the section where that is all that is read.
  const acts = (among: PlacedAsset[]): CardActs => ({
    hrefOf: pathOf,
    onOpen: (id) => onNavigate(pathOf(id)),
    onLook: (item) => setLook({ id: item.id, among: (whole && !q ? loaded! : among).filter((i) => i.asset) }),
    onDownload: ({ asset }) => void (asset && download.start(contentUrlOf(asset.id), asset.name, asset.content_type)),
  });
  if (page.assets === 0 && page.sections.every((s) => !s.title && !s.description)) return <Empty mayEdit={page.can_edit} onEdit={() => onNavigate(`${path}/${encodeURIComponent(page.id)}/edit`)} />;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        {page.assets > SEARCHED_FROM && <SearchInput type="search" maxLength={200} aria-label="Search in this collection" placeholder="Search in this collection" value={typed} onChange={(e) => setTyped(e.target.value)} className="min-w-55 flex-1 max-md:basis-full md:max-w-85" />}
        <span className="flex-1 max-md:hidden" />
        {!q && <JumpMenu page={page} />}
        <ChoiceMenu label="size of the pictures" value={size} options={SIZES} onChange={setSize} />
      </div>
      {q ? <Matches {...{ page, q, size, acts }} onClear={() => setTyped("")} /> : (
        <InSections page={page} loaded={loaded} whole={whole} failed={read.isError} onAgain={again} size={size} acts={acts} />
      )}
      {look && <Look look={look} onLook={(id) => setLook({ ...look, id })} onClose={() => setLook(null)} onOpen={(id) => onNavigate(pathOf(id))} onAgain={again} />}
      {download.dialog}
    </>
  );
}

const Empty = ({ mayEdit, onEdit }: { mayEdit: boolean; onEdit: () => void }) => (
  <div className="rounded-lg border bg-card px-5">
    <Say icon={FolderOpen} title="No assets yet" actions={mayEdit && <Button type="button" onClick={onEdit}>Edit the collection</Button>}>
      {mayEdit ? "Add assets and arrange them in sections in the editor." : "The assets appear here when the owner adds them."}
    </Say>
  </div>
);

interface InSectionsProps {
  page: CollectionPageAnswer;
  /** What the first page of the assets holds, once it is read. */
  loaded?: PlacedAsset[];
  /** That is all of them. */
  whole: boolean;
  failed: boolean;
  onAgain: () => void;
  size: PictureSize;
  acts: (among: PlacedAsset[]) => CardActs;
}

function InSections({ page, loaded, whole, failed, onAgain, size, acts }: InSectionsProps) {
  if (failed && !loaded) return <NotLoaded what="The assets" onRetry={onAgain} />;
  return page.sections.map((s, i) => {
    if (s.assets > 0 && !loaded) return i < 3 && <Waiting key={s.id} n={Math.min(s.assets, 4)} size={size} />;
    const items = (loaded ?? []).filter((p) => p.section_id === s.id);
    return <Section key={s.id} collection={page.id} section={s} at={i} alone={page.sections.length === 1} items={items.length >= s.assets || whole ? items : undefined} size={size} acts={acts} />;
  });
}

/** The way to a section, where the list of them does not stand beside the page. */
function JumpMenu({ page: { sections } }: { page: CollectionPageAnswer }) {
  if (sections.length < 2) return null;
  return <span className="lg:hidden"><ChoiceMenu label="Go to a section" value="" options={sections.map((s, i) => ({ value: String(i), label: `${titleOf(s, i)} · ${plural(s.assets, "asset")}` }))} onChange={(i) => setTimeout(() => goToSection(Number(i)))} /></span>;
}

/** The assets with the words that were typed, under the titles of their sections. */
function Matches({ page, q, size, acts, onClear }: { page: CollectionPageAnswer; q: string; size: PictureSize; acts: (among: PlacedAsset[]) => CardActs; onClear: () => void }) {
  const read = usePlacedAssets(page.id, { q });
  const items = read.data?.pages.flatMap((p) => p.items);
  if (read.isError && !items) return <NotLoaded what="The search" onRetry={() => void read.refetch()} />;
  if (!items) return <Waiting n={4} size={size} />;
  const total = read.data!.pages[0]!.total;
  if (total === 0) return <div className="rounded-lg border bg-card px-5"><Say icon={Search} title="No asset matches" actions={<Button type="button" onClick={onClear}>Clear the search</Button>}>“{q}”</Say></div>;
  return (
    <>
      <p role="status" className="text-muted-foreground">{plural(total, "asset matches", "assets match")}</p>
      {page.sections.map((s, i) => {
        const here = items.filter((p) => p.section_id === s.id);
        if (here.length === 0) return null;
        return <section key={s.id} aria-label={titleOf(s, i)} className="grid grid-cols-[minmax(0,1fr)] gap-2.5"><h2 className="text-base font-semibold wrap-anywhere">{titleOf(s, i)}</h2><Cards items={here} size={size} acts={acts(items)} first={page.sections.length > MANY_SECTIONS ? 6 : undefined} /></section>;
      })}
      {read.hasNextPage && <div><Button type="button" variant="outline" busy={read.isFetchingNextPage && "Loading…"} onClick={() => void read.fetchNextPage()}>Show more</Button></div>}
    </>
  );
}

/** One asset, looked at without leaving the collection, and the way on to the next. */
function Look({ look, onLook, onClose, onOpen, onAgain }: { look: { id: string; among: PlacedAsset[] }; onLook: (id: string) => void; onClose: () => void; onOpen: (asset: string) => void; onAgain: () => void }) {
  const at = look.among.findIndex((i) => i.id === look.id);
  const { asset } = look.among[at]!;
  return (
    <QuickLook
      id={asset!.id}
      row={asset}
      settled
      steps={{ at, total: look.among.length, onStep: (by) => { const to = look.among[at + by]; if (to) onLook(to.id); } }}
      onClose={onClose}
      onOpen={() => onOpen(asset!.id)}
      onAgain={onAgain}
    />
  );
}
