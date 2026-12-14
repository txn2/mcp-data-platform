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
import { errorText } from "./siteFormat";

/** The screens a page is captured at: one, or all three in one capture. */
type Screens = CaptureSize | "all";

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
];

/** A capture's screens as its route takes them. */
function screensBody(screens: Screens): Pick<CaptureBody, "size" | "sizes"> {
  return screens === "all" ? { sizes: ["phone", "tablet", "desktop"] } : { size: screens };
}

/** Every picture of a capture: the list it returns, or the one it is. */
function picturesOf(shot: SiteCapture): CapturePicture[] {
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
  // A picture of one element or area is a part of the page, never all of it.
  const whole = look.subject === "page";
  const submit = () => capture.mutate({ path: path.trim() || "/", ...screensBody(screens), full_page: full && whole, ...lookBody(look) });
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[620px]">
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
          <div className="flex flex-wrap items-center gap-3">
            <SegmentedControl label="Screen" value={screens} onChange={setScreens} options={SIZES} className="flex-wrap shrink" />
            <SegmentedControl label="Colors" value={look.scheme} onChange={(scheme) => setLook({ ...look, scheme })} options={SCHEMES} />
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" checked={full && whole} disabled={!whole} onChange={(e) => setFull(e.target.checked)} />
              Full page
            </label>
          </div>
          <LookFields look={look} onChange={setLook} />
          <Button type="submit" disabled={capture.isPending}>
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
  return <Captured site={site} env={env} shot={capture.data} sized={Boolean(sent?.clip || sent?.clip_selector || sent?.output_width)} />;
}

/** What a capture under way is doing: its steps, then drawing the page. */
function pendingLine(sent: CaptureBody | undefined): string {
  const n = sent?.steps?.length ?? 0;
  const path = sent?.path ?? "/";
  if (!n) return `Drawing ${path} as you.`;
  return `Running ${n === 1 ? "1 step" : `${n} steps`} on ${path}, then drawing it as you.`;
}

function Captured({ site, env, shot, sized }: { site: string; env: string; shot: SiteCapture; sized: boolean }) {
  return (
    <div className="min-w-0 space-y-3" data-testid="captured">
      <Findings shot={shot} />
      {picturesOf(shot).map((p, i, all) => {
        const part = all.slice(0, i + 1).filter((o) => o.size === p.size).length;
        return <Picture key={`${p.size}-${p.y}`} site={site} env={env} path={shot.path} shot={p} part={part} sized={sized} several={all.length > 1} />;
      })}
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

function Picture({ sized, several, ...p }: PictureProps & { sized: boolean; several: boolean }) {
  const { shot, env, path, part } = p;
  const name = `${path} of ${env}`;
  const place = `${shot.size}${shot.y > 0 ? `, from ${shot.y} px down` : ""}`;
  return (
    <div className="min-w-0 space-y-2" data-testid={`picture-${shot.size}-${part}`}>
      <img src={shot.image} alt={several ? `${name}, ${place}` : name} className="max-h-[60dvh] max-w-full rounded-md border object-contain" />
      <p className="text-xs text-muted-foreground" data-testid="picture-line">
        {several ? `${place} · ` : ""}
        {pictureLine(shot, sized || several)}
      </p>
      <CaptureActions {...p} />
    </div>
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
                It is {p.page_width} px wide on a {SCREENS[p.size].width} px {SCREENS[p.size].name}.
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
                  <span className="font-mono">{f.url}</span> {f.status ? f.status : f.reason}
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
