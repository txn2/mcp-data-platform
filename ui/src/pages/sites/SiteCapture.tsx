import { useState } from "react";
import { useCaptureSite, type CapturePicture, type CaptureSize, type Site, type SiteCapture, type SiteEnvironment } from "@/api/portal/hooks/sites";
import { useUploadResource } from "@/api/resources/hooks";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import type { CaptureBody } from "@/api/portal/hooks/siteContent";
import { useAuthStore } from "@/stores/auth";
import { CaptureAccount } from "./SiteCaptureAccount";
import { Failure } from "./SiteParts";
import { LookFields, OPENING_LOOK, SCHEMES, lookBody, type Look } from "./SiteCaptureLook";
import {
  AccessibilityCard,
  LoadedFiles,
  OPENING_REPORTS,
  OPENING_SCREEN,
  ReportFields,
  WidthFields,
  reportsBody,
  screenBody,
  screenError,
  scrolledLine,
  type Reports,
  type ScreenSize,
} from "./SiteCaptureReport";
import { errorText } from "./siteFormat";

/** The screens a page is captured at: one, all three in one capture, or a width typed (#3075). */
type Screens = CaptureSize | "all" | "width";

const SCREENS: Record<CaptureSize, { name: string; width: number }> = {
  phone: { name: "phone", width: 390 },
  tablet: { name: "tablet", width: 820 },
  desktop: { name: "screen", width: 1280 },
};

const SIZES: { value: Screens; label: string; text: string }[] = [
  { value: "phone", label: "Phone, 390 px", text: "Phone, 390 px" },
  { value: "tablet", label: "Tablet, 820 px", text: "Tablet, 820 px" },
  { value: "desktop", label: "Desktop, 1280 px", text: "Desktop, 1280 px" },
  { value: "all", label: "All three", text: "All three" },
  { value: "width", label: "Width", text: "Width" },
];

/** A capture's screens as its route takes them. */
function screensBody(screens: Screens, size: ScreenSize): Pick<CaptureBody, "size" | "sizes" | "width" | "height"> {
  if (screens === "width") return screenBody(size);
  return screens === "all" ? { sizes: ["phone", "tablet", "desktop"] } : { size: screens };
}

/** A screen as a finding names it: a size's, or a typed width's. */
function screenOf(size: string): { name: string; width: number } {
  return SCREENS[size as CaptureSize] ?? { name: "screen", width: Number.parseInt(size, 10) };
}

/** Every picture of a capture: the list it returns, or the one it is. */
function picturesOf(shot: SiteCapture | null): CapturePicture[] {
  if (!shot) return [];
  return shot.pictures ?? [{ ...shot, y: 0, page_height: 0 }];
}

/** The Resources folder a picture is saved in. */
const FOLDER = "captures";

/** A file name for a picture of a page: "city-news-dev-blog-launch-phone.png", and "-2" for a long page's second. */
export function captureName(site: string, env: string, path: string, shot: Pick<CapturePicture, "size" | "image">, part = 1): string {
  const page = path.split("?")[0]!.replace(/[^a-zA-Z0-9]+/g, "-").replace(/^-+|-+$/g, "") || "home";
  return `${site}-${env}-${page}-${shot.size}${part > 1 ? `-${part}` : ""}.${extensionOf(shot.image)}`;
}

/** The file extension of a picture's data URL: jpg, webp or png. */
function extensionOf(dataURL: string): string {
  if (dataURL.startsWith("data:image/jpeg")) return "jpg";
  if (dataURL.startsWith("data:image/webp")) return "webp";
  return "png";
}

/** What a picture is, as its result line says it: "WebP · 400 × 150 px · 18 KB". */
export function pictureLine(shot: Pick<CapturePicture, "image" | "width" | "height">, sized: boolean): string {
  const format = { jpg: "JPEG", webp: "WebP", png: "PNG" }[extensionOf(shot.image)];
  const body = shot.image.split(",")[1] ?? "";
  const kb = Math.max(1, Math.round((body.length * 3) / 4 / 1024));
  return [format, sized ? `${shot.width} × ${shot.height} px` : "", `${kb} KB`].filter(Boolean).join(" · ");
}

/** A data URL's bytes. */
function bytesOf(dataURL: string): Blob {
  const [head = "", body = ""] = dataURL.split(",");
  const raw = Uint8Array.from(atob(body), (c) => c.charCodeAt(0));
  return new Blob([raw], { type: /^data:([^;]+)/.exec(head)?.[1] ?? "image/png" });
}

// CaptureDialog draws a page of an environment as the person sees it (#2949),
// at a phone's width, a tablet's, a desktop's or all three (#3006), and says
// what did not load. Its other
// options (#3029) draw it dark, crop it to an element or an area, set the
// picture's width and format, and take steps on the page first; left as they
// open, it draws what it always drew.
export function CaptureDialog({ site, env, onClose }: { site: Site; env: SiteEnvironment; onClose: () => void }) {
  const capture = useCaptureSite(site.name, env.name);
  const [path, setPath] = useState("/");
  const [screens, setScreens] = useState<Screens>("phone");
  const [full, setFull] = useState(false);
  const [look, setLook] = useState<Look>(OPENING_LOOK);
  const [size, setSize] = useState<ScreenSize>(OPENING_SCREEN);
  const [reports, setReports] = useState<Reports>(OPENING_REPORTS);
  const [writes, setWrites] = useState(false);
  // Only the site's default environment lets a capture write (#3113).
  const dev = env.name === "dev";
  // A picture of one element or area is a part of the page, never all of it.
  const whole = look.subject === "page";
  const refused = screens === "width" ? screenError(size) : "";
  const submit = () => {
    if (refused) return;
    capture.mutate({ path: path.trim() || "/", ...screensBody(screens, size), full_page: full && whole, ...lookBody(look), ...reportsBody(reports), ...(dev && writes ? { allow_writes: true } : {}) });
  };
  const beside = picturesOf(capture.data ?? null).some((p) => p.accessibility);
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className={`max-h-[90dvh] overflow-y-auto ${beside ? "sm:max-w-[1120px]" : "sm:max-w-[620px]"}`}>
        <DialogHeader>
          <DialogTitle>Capture a page of {env.name}</DialogTitle>
          <DialogDescription>{site.name}</DialogDescription>
        </DialogHeader>
        <CaptureAccount site={site.name} env={env.name} />
        <form
          className="min-w-0 space-y-3"
          onSubmit={(e) => {
            e.preventDefault();
            submit();
          }}
        >
          <div className="space-y-1">
            <Label htmlFor="capture-path">Path</Label>
            <Input id="capture-path" className="font-mono" value={path} onChange={(e) => setPath(e.target.value)} />
          </div>
          <SegmentedControl label="Screen" value={screens} onChange={setScreens} options={SIZES} className="flex-wrap shrink" />
          {screens === "width" && <WidthFields size={size} onChange={setSize} />}
          <div className="flex flex-wrap items-center gap-3">
            <SegmentedControl label="Colors" value={look.scheme} onChange={(scheme) => setLook({ ...look, scheme })} options={SCHEMES} />
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" checked={full && whole} disabled={!whole} onChange={(e) => setFull(e.target.checked)} />
              Full page
            </label>
          </div>
          {dev && (
            <div className="space-y-0.5">
              <label className="flex items-center gap-2 text-sm">
                <input type="checkbox" checked={writes} onChange={(e) => setWrites(e.target.checked)} />
                Allow writes
              </label>
              <p className="text-xs text-muted-foreground">Saves the page makes go to this environment&apos;s own endpoints, as you. Forms that post to the platform&apos;s address are sent as a visitor. What they store is real, so use values you can find and remove.</p>
            </div>
          )}
          <details open className="border-t pt-3">
            <summary className="cursor-pointer text-sm">Steps and picture</summary>
            <div className="mt-3 space-y-3">
              <LookFields look={look} onChange={setLook} />
            </div>
          </details>
          <div className="border-t pt-3">
            <ReportFields reports={reports} onChange={setReports} />
          </div>
          <Button type="submit" disabled={capture.isPending || Boolean(refused)}>
            {capture.isPending ? "Capturing…" : "Capture"}
          </Button>
        </form>
        <Outcome site={site.name} env={env.name} capture={capture} />
      </DialogContent>
    </Dialog>
  );
}

/** Outcome is what a capture is doing, or what it drew or was refused. */
function Outcome({ site, env, capture }: { site: string; env: string; capture: ReturnType<typeof useCaptureSite> }) {
  if (capture.isPending) {
    return (
      <p className="text-sm text-muted-foreground" role="status">
        {pendingLine(capture.variables)}
      </p>
    );
  }
  if (capture.error) return <Failure text={errorText(capture.error, "The page could not be captured")} testId="capture-refused" />;
  if (!capture.data) return null;
  const sent = capture.variables;
  return <Captured site={site} env={env} shot={capture.data} sized={sizedBy(sent)} kept={Boolean(sent?.keep_scroll)} wrote={Boolean(sent?.allow_writes)} />;
}

/** sizedBy reports whether a capture asked for a picture of its own size: a part of the page, a width, or an output width. */
function sizedBy(sent: CaptureBody | undefined): boolean {
  return Boolean(sent?.clip || sent?.clip_selector || sent?.output_width || sent?.width);
}

/** What a capture under way is doing: its steps, then drawing the page. */
function pendingLine(sent: CaptureBody | undefined): string {
  const n = sent?.steps?.length ?? 0;
  const path = sent?.path ?? "/";
  if (!n) return `Drawing ${path} as you.`;
  return `Running ${n === 1 ? "1 step" : `${n} steps`} on ${path}, then drawing it as you.`;
}

// Captured is what was drawn: what was found, each picture with the files
// its page loaded, and what the accessibility rules found beside them (below
// them on a narrow screen).
function Captured({ site, env, shot, sized, kept, wrote }: { site: string; env: string; shot: SiteCapture; sized: boolean; kept: boolean; wrote: boolean }) {
  const pictures = picturesOf(shot);
  return (
    <div className="grid min-w-0 gap-4 min-[900px]:grid-cols-[minmax(0,1fr)_minmax(0,26rem)]" data-testid="captured">
      <div className="min-w-0 space-y-3">
        <Findings shot={shot} />
        <Drawn shot={shot} wrote={wrote} />
        {pictures.map((p, i, all) => {
          const part = all.slice(0, i + 1).filter((o) => o.size === p.size).length;
          return <Picture key={`${p.size}-${p.y}`} site={site} env={env} path={shot.path} shot={p} part={part} sized={sized} kept={kept} several={all.length > 1} />;
        })}
      </div>
      <AccessibilityCard pictures={pictures} />
    </div>
  );
}

interface PictureProps {
  site: string;
  env: string;
  path: string;
  shot: CapturePicture;
  /** Which of its screen's pictures this is, down the page. */
  part: number;
}

function Picture({ sized, several, kept, ...p }: PictureProps & { sized: boolean; several: boolean; kept: boolean }) {
  const { shot, env, path, part } = p;
  const name = `${path} of ${env}`;
  const place = `${shot.size}${shot.y > 0 ? `, from ${shot.y} px down` : ""}`;
  return (
    <div className="min-w-0 space-y-2" data-testid={`picture-${shot.size}-${part}`}>
      <img src={shot.image} alt={several ? `${name}, ${place}` : name} className="max-h-[60dvh] max-w-full rounded-md border object-contain" />
      <p className="text-xs text-muted-foreground" data-testid="picture-line">
        {several ? `${place} · ` : ""}
        {[pictureLine(shot, sized || several), kept && shot.y === 0 ? scrolledLine(shot.scroll_y) : ""].filter(Boolean).join(" · ")}
      </p>
      <CaptureActions {...p} />
      {shot.loaded && shot.y === 0 && <LoadedFiles loaded={shot.loaded} />}
    </div>
  );
}

/** Unsettled is the note a capture carries for a page still busy at its deadline (#3112). */
export function unsettledNote(shot: Pick<SiteCapture, "settled" | "notes">): string {
  if (shot.settled !== false) return "";
  return shot.notes.find((n) => n.includes("had not settled")) ?? "The page had not settled: this picture is the page as it stood.";
}

/** Drawn is where the page was drawn (#3126), whether it settled (#3112) and the writes it made (#3113). */
function Drawn({ shot, wrote }: { shot: SiteCapture; wrote: boolean }) {
  const unsettled = unsettledNote(shot);
  const writes = shot.writes ?? [];
  return (
    <>
      {unsettled && (
        <Alert variant="warning" data-testid="capture-unsettled">
          <AlertDescription>{unsettled}</AlertDescription>
        </Alert>
      )}
      {shot.drawn_at && (
        <p className="break-all text-xs text-muted-foreground" data-testid="capture-drawn-at">
          Drawn at <span className="font-mono">{shot.drawn_at}</span>
        </p>
      )}
      {wrote && (
        <div className="space-y-1 text-sm" data-testid="capture-writes">
          <p className="font-medium">Writes</p>
          {writes.length === 0 ? (
            <p className="text-xs text-muted-foreground">The page made no write.</p>
          ) : (
            <ul className="space-y-0.5">
              {writes.map((w, i) => (
                <li key={`${w.method}-${w.endpoint}-${i}`} className="break-all">
                  <span className="font-mono">
                    {w.method} {w.endpoint}
                  </span>{" "}
                  {w.status}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </>
  );
}

/** What was found drawing the page: no such page, wider than the screen, files that did not load. */
function Findings({ shot }: { shot: SiteCapture }) {
  const wide = picturesOf(shot).filter((p) => p.wider_than_screen && p.y === 0);
  return (
    <>
      {shot.not_found && (
        <Alert variant="warning">
          <AlertDescription>
            This site has no page at {shot.path}. This is its Not found page.
          </AlertDescription>
        </Alert>
      )}
      {!shot.not_found && shot.status >= 400 && (
        <Alert variant="warning">
          <AlertDescription>The page answered {shot.status}.</AlertDescription>
        </Alert>
      )}
      {wide.length > 0 && (
        <Alert variant="warning">
          <AlertTitle>The page is wider than the screen</AlertTitle>
          <AlertDescription>
            {wide.map((p) => (
              <p key={p.size}>
                It is {p.page_width} px wide on a {screenOf(p.size).width} px {screenOf(p.size).name}.
              </p>
            ))}
          </AlertDescription>
        </Alert>
      )}
      {shot.failed.length > 0 && (
        <Alert variant="warning">
          <AlertTitle>{shot.failed.length === 1 ? "1 file did not load" : `${shot.failed.length} files did not load`}</AlertTitle>
          <AlertDescription>
            <ul className="space-y-0.5">
              {shot.failed.map((f) => (
                <li key={f.url} className="break-all">
                  <span className="font-mono">{f.url}</span> {f.reason ? f.reason.charAt(0).toUpperCase() + f.reason.slice(1) : f.status}
                </li>
              ))}
            </ul>
          </AlertDescription>
        </Alert>
      )}
      {shot.cut_off && <p className="text-xs text-muted-foreground">The page goes on below the last picture.</p>}
    </>
  );
}

function CaptureActions({ site, env, path, shot, part }: PictureProps) {
  const upload = useUploadResource();
  const userId = useAuthStore((s) => s.user?.user_id ?? "");
  const name = captureName(site, env, path, shot, part);
  const save = () => {
    const form = new FormData();
    form.append("scope", "user");
    form.append("scope_id", userId);
    form.append("display_name", name);
    form.append("description", `${path} of ${env} on ${site}`);
    form.append("category", "other");
    form.append("path", FOLDER);
    form.append("file", bytesOf(shot.image), `${Date.now()}-${name}`);
    upload.mutate(form);
  };
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" size="sm" asChild>
          <a href={shot.image} download={name}>
            Download
          </a>
        </Button>
        <Button variant="outline" size="sm" onClick={save} disabled={upload.isPending || upload.isSuccess}>
          Save to Resources
        </Button>
      </div>
      {upload.isSuccess && (
        <p className="text-sm text-muted-foreground" role="status">
          Saved to the {FOLDER} folder of My Resources.
        </p>
      )}
      {upload.error && <Failure text={errorText(upload.error, "The picture could not be saved")} />}
    </div>
  );
}
