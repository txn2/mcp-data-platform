import { useState } from "react";
import { useCaptureSite, type CaptureSize, type Site, type SiteCapture, type SiteEnvironment } from "@/api/portal/hooks/sites";
import { useUploadResource } from "@/api/resources/hooks";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useAuthStore } from "@/stores/auth";
import { Failure } from "./SiteParts";
import { errorText } from "./siteFormat";

const SIZES: { value: CaptureSize; label: string; text: string }[] = [
  { value: "phone", label: "Phone, 390 px", text: "Phone, 390 px" },
  { value: "desktop", label: "Desktop, 1280 px", text: "Desktop, 1280 px" },
];

/** The Resources folder a picture is saved in. */
const FOLDER = "captures";

/** A file name for a picture of a page: "city-news-dev-blog-launch-phone.png". */
export function captureName(site: string, env: string, shot: SiteCapture): string {
  const page = shot.path.split("?")[0]!.replace(/[^a-zA-Z0-9]+/g, "-").replace(/^-+|-+$/g, "") || "home";
  return `${site}-${env}-${page}-${shot.size}.${shot.image.startsWith("data:image/jpeg") ? "jpg" : "png"}`;
}

/** A data URL's bytes. */
function bytesOf(dataURL: string): Blob {
  const [head = "", body = ""] = dataURL.split(",");
  const raw = Uint8Array.from(atob(body), (c) => c.charCodeAt(0));
  return new Blob([raw], { type: /^data:([^;]+)/.exec(head)?.[1] ?? "image/png" });
}

// CaptureDialog draws a page of an environment as the person sees it (#2949),
// at a phone's width or a desktop's, and says what did not load.
export function CaptureDialog({ site, env, onClose }: { site: Site; env: SiteEnvironment; onClose: () => void }) {
  const capture = useCaptureSite(site.name, env.name);
  const [path, setPath] = useState("/");
  const [size, setSize] = useState<CaptureSize>("phone");
  const [full, setFull] = useState(false);
  const submit = () => capture.mutate({ path: path.trim() || "/", size, full_page: full });
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[620px]">
        <DialogHeader>
          <DialogTitle>Capture a page of {env.name}</DialogTitle>
          <DialogDescription>{site.name}</DialogDescription>
        </DialogHeader>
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
            <SegmentedControl label="Screen" value={size} onChange={setSize} options={SIZES} />
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" checked={full} onChange={(e) => setFull(e.target.checked)} />
              Full page
            </label>
          </div>
          <Button type="submit" disabled={capture.isPending}>
            Capture
          </Button>
        </form>
        {capture.isPending && (
          <p className="text-sm text-muted-foreground" role="status">
            Drawing {capture.variables.path} as you.
          </p>
        )}
        {!capture.isPending && capture.error && <Failure text={errorText(capture.error, "The page could not be captured")} testId="capture-refused" />}
        {!capture.isPending && capture.data && <Captured site={site.name} env={env.name} shot={capture.data} />}
      </DialogContent>
    </Dialog>
  );
}

function Captured({ site, env, shot }: { site: string; env: string; shot: SiteCapture }) {
  return (
    <div className="min-w-0 space-y-3" data-testid="captured">
      <Findings shot={shot} />
      <img src={shot.image} alt={`${shot.path} of ${env}`} className="max-h-[60dvh] max-w-full rounded-md border object-contain" />
      <CaptureActions site={site} env={env} shot={shot} />
    </div>
  );
}

/** What was found drawing the page: no such page, wider than the screen, files that did not load. */
function Findings({ shot }: { shot: SiteCapture }) {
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
      {shot.wider_than_screen && (
        <Alert variant="warning">
          <AlertTitle>The page is wider than the screen</AlertTitle>
          <AlertDescription>
            It is {shot.page_width} px wide on a {shot.width} px {shot.size === "phone" ? "phone" : "screen"}.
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
      {shot.cut_off && <p className="text-xs text-muted-foreground">The page is longer than this picture.</p>}
    </>
  );
}

function CaptureActions({ site, env, shot }: { site: string; env: string; shot: SiteCapture }) {
  const upload = useUploadResource();
  const userId = useAuthStore((s) => s.user?.user_id ?? "");
  const name = captureName(site, env, shot);
  const save = () => {
    const form = new FormData();
    form.append("scope", "user");
    form.append("scope_id", userId);
    form.append("display_name", name);
    form.append("description", `${shot.path} of ${env} on ${site}`);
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
