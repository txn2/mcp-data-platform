import { useRef, useState } from "react";
import { Camera, ChevronLeft, ChevronRight, CircleCheck, Crop, Download, FolderPlus, MousePointerClick, TriangleAlert } from "lucide-react";
import { useMutation } from "@tanstack/react-query";

import { downloadPicture, downloadPictures, pictureAddress, savePicture, useCapture, useCaptureAccount, usePageElements, type AccessibilityProblem, type Capture, type CapturePicture, type CaptureView, type Rect } from "@/api/sites/captures";
import type { Site } from "@/api/sites/site";
import { Button, IconButton } from "@/components/ui/button";
import { SegmentField } from "@/components/ui/choice-field";
import { Loading, LoadingRows, Note, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { failureMessage, saveBlob } from "@/lib/download";
import { formatBytes } from "@/lib/format";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { PageLink } from "../parts";
import { quoted, wordsOf, type Navigate } from "../words";
import { formOf, sizeWord, type CaptureForm } from "./captureForm";
import { EarlierPictures } from "./EarlierPictures";
import { AccessibilityFound, blockedOn, Files, Warnings } from "./Findings";
import { PagePicture, type Picking } from "./PagePicture";

const FOLDER = "captures";

interface ResultProps {
  site: Site;
  id: string;
  /** What was asked last, with the texts that were typed. */
  form: CaptureForm;
  starting: boolean;
  error: Error | null;
  onTake: (form: CaptureForm) => void;
  onEdit: (form: CaptureForm, more: boolean) => void;
  onOpen: (id: string) => void;
  onNavigate: Navigate;
  onClose: () => void;
}

/** An earlier picture is taken again as it was. Only the texts that were typed are not kept. */
const likeIt = (c: Capture | undefined, form: CaptureForm) => (!c || (c.path === form.path && c.asked.steps?.length === form.steps.length) ? form : formOf(c));

/** One picture with what is wrong on the page beside it, and the others of this person. */
export function CaptureResult(props: ResultProps) {
  const { site, id, starting, error, form, onEdit, onClose } = props;
  const read = useCapture(site.name, id);
  const c = read.data;
  const like = likeIt(c, form);
  return (
    <Sheet
      open
      wide
      onClose={onClose}
      title={c ? `Screenshot of ${c.path.slice(0, 120)}` : "Screenshot"}
      about={c && `${quoted(site.name)}, ${c.environment}, release ${sayCount(c.release)}, ${sayWhen(new Date(c.created_at))}`}
      dirty={false}
      failure={error && <Note tone="error" title="The screenshot could not be taken">{wordsOf(error)}</Note>}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Close</Button><Button type="button" busy={starting && "Starting…"} onClick={() => onEdit(like, false)}><Camera aria-hidden />Take another…</Button></>}
    >
      {read.isError && <NotLoaded what="The screenshot" onRetry={() => void read.refetch()} />}
      {read.isLoading && <Loading label="Loading the screenshot"><LoadingRows rows={6} /></Loading>}
      {c && <Shown key={c.id} {...props} capture={c} like={like} />}
    </Sheet>
  );
}

/** What was found on the screen of one picture. */
const viewOf = (c: Capture, size: string): CaptureView => {
  const all = c.found?.pictures ?? [];
  return { ...c.found, size, ...all.find((p) => p.size === size) };
};

/** In which part of a long page a problem is, or -1. */
function partWith(p: AccessibilityProblem, view: CaptureView, parts: CapturePicture[]): number {
  const first = view.places?.marked?.[p.selectors[0] ?? ""];
  return first ? parts.findIndex((x) => first.y >= x.shows.y && first.y < x.shows.y + x.shows.height) : -1;
}

function Shown(props: ResultProps & { capture: Capture; like: CaptureForm }) {
  const { site, capture: c, like, onTake, onNavigate } = props;
  const problems = useRef<HTMLDivElement>(null);
  const sizes = [...new Set(c.pictures.map((p) => p.size))];
  const [size, setSize] = useState(sizes[0] ?? "");
  const [part, setPart] = useState(0);
  const [marked, setMarked] = useState<AccessibilityProblem | null>(null);
  const parts = c.pictures.filter((p) => p.size === size);
  const picture = parts[part] ?? parts[0];
  if (!picture) return <p>This screenshot was deleted.</p>;
  const view = viewOf(c, size);
  const show = (p: AccessibilityProblem | null) => {
    setMarked(p);
    const at = p ? partWith(p, view, parts) : -1;
    if (at >= 0) setPart(at);
  };
  const words = countWords(c, view);
  const index = c.pictures.indexOf(picture);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
      <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-2.5">
        {words && <Button type="button" variant="link" wrap className="justify-self-start px-0 text-left md:hidden" onClick={() => problems.current?.focus()}><TriangleAlert aria-hidden />{words}</Button>}
        {sizes.length > 1 && <SegmentField label="Screen" value={size} onChange={(s) => { setSize(s); setPart(0); setMarked(null); }} options={sizes.map((s) => ({ value: s, label: sizeWord(s) }))} />}
        <Select {...props} index={index} marks={(marked?.selectors ?? []).flatMap((s) => view.places?.marked?.[s] ?? [])} />
        <div className="flex flex-wrap items-center gap-2 text-muted-foreground">
          <span className="min-w-0 flex-1">{sizes.length === 1 && `${sizeWord(size)}. `}{sayPicture(picture)}</span>
          {parts.length > 1 && <PartSteps part={part} of={parts.length} onPart={setPart} />}
        </div>
        <Keep site={site.name} capture={c} number={index + 1} onNavigate={onNavigate} />
      </div>
      <div ref={problems} tabIndex={-1} role="group" aria-label="Problems and other screenshots" className="grid grid-cols-[minmax(0,1fr)] content-start gap-4 outline-none">
        <Problems site={site.name} capture={c} view={view} clean={!words} marked={marked} onShow={show} onAgain={() => onTake(like)} />
        <EarlierPictures site={site.name} now={c.id} onOpen={props.onOpen} />
      </div>
    </div>
  );
}

const sayPicture = (p: CapturePicture) => `${sayCount(p.width)} × ${sayCount(p.height)} pixels, ${p.content_type.replace("image/", "").toUpperCase()}, ${formatBytes(p.bytes)}`;

function PartSteps({ part, of, onPart }: { part: number; of: number; onPart: (part: number) => void }) {
  return (
    <span className="flex items-center gap-1">
      <IconButton type="button" variant="ghost" label="Previous part" reason={part === 0 ? "This is the first part." : undefined} onClick={() => onPart(part - 1)}><ChevronLeft aria-hidden /></IconButton>
      <span role="status">Part {part + 1} of {of}</span>
      <IconButton type="button" variant="ghost" label="Next part" reason={part >= of - 1 ? "This is the last part." : undefined} onClick={() => onPart(part + 1)}><ChevronRight aria-hidden /></IconButton>
    </span>
  );
}

function Problems({ site, capture: c, view, clean, marked, onShow, onAgain }: { site: string; capture: Capture; view: CaptureView; clean: boolean; marked: AccessibilityProblem | null; onShow: (p: AccessibilityProblem | null) => void; onAgain: () => void }) {
  const account = useCaptureAccount(site, c.environment).data;
  return (
    <>
      <Warnings capture={c} view={view} signIn={account?.needed === true && !account.signed_in} />
      <Files capture={c} view={view} />
      {view.accessibility && <AccessibilityFound key={view.size} found={view.accessibility} shown={marked} onShow={onShow} onAgain={onAgain} />}
      {clean && !view.accessibility && <p className="flex items-center gap-1.5 text-ok"><CircleCheck aria-hidden className="size-3.5" />All files of the page loaded</p>}
    </>
  );
}

/** How much is wrong, over the picture on a phone, where the problems are below it. */
function countWords(c: Capture, view: CaptureView): string {
  const f = c.found;
  if (!f) return "";
  const failed = f.failed.length;
  const { things, unlisted } = blockedOn(c);
  const blocked = things.length + unlisted;
  const hard = view.accessibility?.total ?? 0;
  return [f.not_found && "Page not found", f.status >= 500 && "Page error", view.wider_than_screen && "Too wide for this screen", failed > 0 && `${plural(failed, "file")} did not load`, blocked > 0 && `${plural(blocked, "item")} blocked`, hard > 0 && plural(hard, "accessibility problem")].filter(Boolean).join(", ");
}

/** What to do next while a part of the page is chosen. */
function sayPicking(picking: Picking, reading: boolean, area: Rect | null, corner: boolean): string {
  if (picking === "element") return reading ? "Loading page elements…" : "Select an element in the screenshot.";
  if (area) return `The area is ${sayCount(area.width)} × ${sayCount(area.height)} pixels.`;
  return corner ? "Select the opposite corner." : "Drag to select an area, or select two opposite corners.";
}

/** The picture, and taking only a part of its page next. */
function Select({ site, capture: c, index, marks, like, onTake, onEdit }: { site: Site; capture: Capture; index: number; marks: Rect[]; like: CaptureForm; onTake: (form: CaptureForm) => void; onEdit: (form: CaptureForm, more: boolean) => void }) {
  const [picking, setPicking] = useState<Picking>("");
  const [area, setArea] = useState<Rect | null>(null);
  const [corner, setCorner] = useState<{ x: number; y: number } | null>(null);
  const picture = c.pictures[index]!;
  const places = usePageElements(site.name, c.environment, { path: c.path, ...(c.asked.width ? { width: c.asked.width } : { size: picture.size }) }, picking === "element");
  const pick = (next: Picking) => {
    setPicking(next);
    setArea(null);
    setCorner(null);
  };
  return (
    <>
      {picking && (
        <div className="flex flex-wrap items-center gap-2 rounded-md border bg-muted px-3 py-2">
          <span role="status" className="min-w-40 flex-1">{sayPicking(picking, places.isLoading, area, corner !== null)}</span>
          {picking === "area" && <AreaActions area={area} onType={() => onEdit({ ...like, of: "area", area: area ?? like.area }, true)} onTake={(of) => onTake({ ...like, of: "area", area: of, full: false })} />}
          <Button type="button" variant="outline" onClick={() => pick("")}>Cancel</Button>
        </div>
      )}
      {places.isError && <NotLoaded small what="The elements of the page" onRetry={() => void places.refetch()} />}
      <PagePicture src={pictureAddress(site.name, c.id, index + 1)} picture={picture} alt={`Screenshot of ${c.path}, ${sizeWord(picture.size)}`} marks={marks} picking={picking} places={places.data?.elements ?? []} area={area} corner={corner} onElement={(element) => onTake({ ...like, of: "element", element, full: false })} onArea={setArea} onCorner={(p) => { setArea(null); setCorner(p); }} />
      {!picking && isWhole(c) && <OnlyPart onPick={pick} />}
    </>
  );
}

/** A picture of a page that exists, and not of a part of it already. */
const isWhole = ({ asked, found }: Capture) => !asked.clip && !asked.clip_selector && !found?.not_found;

function AreaActions({ area, onType, onTake }: { area: Rect | null; onType: () => void; onTake: (area: Rect) => void }) {
  return (
    <>
      <Button type="button" variant="link" className="px-1" onClick={onType}>Enter coordinates…</Button>
      {area && <Button type="button" onClick={() => onTake(area)}>Capture area</Button>}
    </>
  );
}

function OnlyPart({ onPick }: { onPick: (picking: Picking) => void }) {
  return (
    <div className="flex flex-wrap items-center gap-2">
      <span className="text-muted-foreground">Capture part of the page:</span>
      <Button type="button" variant="outline" onClick={() => onPick("element")}><MousePointerClick aria-hidden />Select an element…</Button>
      <Button type="button" variant="outline" onClick={() => onPick("area")}><Crop aria-hidden />Select an area…</Button>
    </div>
  );
}

/** "website-news-may-1" for the first picture of /news/may. */
const fileNameOf = (site: string, c: Capture, number: number) => `${site}-${c.path.replace(/[^a-z0-9]+/gi, "-").replace(/^-|-$/g, "") || "start"}-${number}`.toLowerCase();
const endingOf = (p: CapturePicture) => (p.content_type === "image/jpeg" ? "jpg" : "png");

/** Taking the picture along: on this computer, or in the person's own files. */
function Keep({ site, capture: c, number, onNavigate }: { site: string; capture: Capture; number: number; onNavigate: Navigate }) {
  const ending = endingOf(c.pictures[number - 1]!);
  const name = fileNameOf(site, c, number);
  const several = c.pictures.length > 1;
  const [saved, setSaved] = useState<number[]>([]);
  const load = useMutation({
    mutationFn: async (what: "one" | "all") => {
      const res = await (what === "all" ? downloadPictures(site, c.id) : downloadPicture(site, c.id, number))();
      if (!res.ok) throw new Error(failureMessage(res.status));
      saveBlob(await res.blob(), what === "all" ? `${site}-pictures.zip` : `${name}.${ending}`);
    },
  });
  const loading = load.isPending ? load.variables : undefined;
  return (
    <div className="grid gap-1.5">
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" variant="outline" busy={loading === "one" && "Downloading…"} onClick={() => load.mutate("one")}><Download aria-hidden />{several ? "Download this one" : "Download"}</Button>
        <SaveCopy key={number} site={site} capture={c} number={number} name={`${name}-${c.id.slice(-6)}.${ending}`} saved={saved.includes(number)} onSaved={() => setSaved([...saved, number])} onNavigate={onNavigate} />
        {several && <Button type="button" variant="outline" busy={loading === "all" && "Downloading…"} onClick={() => load.mutate("all")}>Download all {c.pictures.length} (.zip)</Button>}
      </div>
      {load.isError && <p role="alert">The screenshot could not be downloaded. {wordsOf(load.error)}</p>}
    </div>
  );
}

function SaveCopy({ site, capture, number, name, saved, onSaved, onNavigate }: { site: string; capture: Capture; number: number; name: string; saved: boolean; onSaved: () => void; onNavigate: Navigate }) {
  const user = useAuthStore((s) => s.user?.user_id ?? "");
  const save = useMutation({ mutationFn: () => savePicture(site, capture, number, { folder: FOLDER, name, user }), onSuccess: onSaved });
  if (saved) return <span role="status" className="flex flex-wrap items-center gap-1.5"><CircleCheck aria-hidden className="size-3.5 text-ok" />Saved in My files. <PageLink to={`/resources/lib/user/${FOLDER}`} onNavigate={onNavigate}>Open the folder “{FOLDER}”</PageLink></span>;
  return (
    <>
      <Button type="button" variant="outline" busy={save.isPending && "Saving…"} onClick={() => save.mutate()}><FolderPlus aria-hidden />Save to Resources</Button>
      {save.isError && <p role="alert" className="basis-full">The screenshot could not be saved to Resources: {wordsOf(save.error)}</p>}
    </>
  );
}
