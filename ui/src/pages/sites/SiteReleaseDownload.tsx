import { useState } from "react";
import { useExportRelease, type ReleaseExport, type Site, type SiteRelease } from "@/api/portal/hooks/sites";
import { resourceFetchRaw } from "@/api/resources/client";
import { saveDownload, useDownload } from "@/components/download/useDownload";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { formatBytes } from "@/lib/format";
import { errorText } from "./siteFormat";

/** The folder a release's zip is filed in, in the person's own library, and its name (#3093). */
export function defaultSaveAs(site: string, release: number, rendered: boolean): string {
  return `exports/sites/${site}/${site}-${release}${rendered ? "" : "-source"}.zip`;
}

/** splitSaveAs is a "folder/name.zip" as the folder and the file's name. */
export function splitSaveAs(saveAs: string): { path: string; filename: string } {
  const clean = saveAs.trim().replace(/^\/+/, "");
  const at = clean.lastIndexOf("/");
  return at < 0 ? { path: "", filename: clean } : { path: clean.slice(0, at), filename: clean.slice(at + 1) };
}

/** servedLine is the dialog's second line: the site, and where the release is served. */
function servedLine(site: string, served: string[]): string {
  if (served.length === 0) return site;
  const last = served[served.length - 1];
  const names = served.length === 1 ? last : `${served.slice(0, -1).join(", ")} and ${last}`;
  return `${site} · served in ${names}`;
}

/** contentFolders is the content folders a site makes pages from, once each. */
function contentFolders(site: Site): string[] {
  const all = [...(site.media ?? []), ...site.environments.flatMap((e) => e.media ?? [])];
  return [...new Set(all.filter((m) => m.content).map((m) => m.folder))];
}

/**
 * DownloadReleaseDialog files a zip of a release in the person's Resources and
 * then downloads it (#3093): the pages as served or the source files.
 */
export function DownloadReleaseDialog({ site, release, onClose, onNavigate }: { site: Site; release: SiteRelease; onClose: () => void; onNavigate: (path: string) => void }) {
  const [rendered, setRendered] = useState(true);
  const [saveAs, setSaveAs] = useState(defaultSaveAs(site.name, release.number, true));
  const [edited, setEdited] = useState(false);
  const [done, setDone] = useState<ReleaseExport | null>(null);
  const exporter = useExportRelease(site.name);
  const download = useDownload();
  const busy = exporter.isPending;
  const choose = (served: boolean) => {
    setRendered(served);
    if (!edited) setSaveAs(defaultSaveAs(site.name, release.number, served));
  };
  const submit = () => {
    exporter.mutate(
      { release: release.number, body: { rendered, ...splitSaveAs(saveAs) } },
      {
        onSuccess: (got) => {
          setDone(got);
          void download.run(got.resource.filename, saveDownload(() => resourceFetchRaw(`/${got.resource.resource_id}/content`), got.resource.filename));
        },
      },
    );
  };
  return (
    <Dialog open onOpenChange={(open) => !open && !busy && onClose()}>
      <DialogContent>
        {done ? (
          <Done site={site} done={done} onClose={onClose} onNavigate={onNavigate} />
        ) : (
          <>
            <DialogHeader>
              <DialogTitle>Download release {release.number}</DialogTitle>
              <DialogDescription>{busy ? `${site.name} · making the zip` : servedLine(site.name, release.served_in)}</DialogDescription>
            </DialogHeader>
            {exporter.error && (
              <Alert variant="destructive">
                <AlertTitle>The release was not downloaded</AlertTitle>
                <AlertDescription>{errorText(exporter.error, "Try again.")}</AlertDescription>
              </Alert>
            )}
            <Choice site={site} release={release.number} rendered={rendered} busy={busy} onChoose={choose} />
            <div className="space-y-1">
              <Label htmlFor="release-save-as">Save in Resources as</Label>
              <Input
                id="release-save-as"
                className="font-mono"
                value={saveAs}
                disabled={busy}
                onChange={(e) => {
                  setSaveAs(e.target.value);
                  setEdited(true);
                }}
              />
              <p className="text-xs text-muted-foreground">In your library. Nobody else sees it until you share it.</p>
            </div>
            <DialogFooter>
              <Button variant="outline" disabled={busy} onClick={onClose}>
                Cancel
              </Button>
              <Button disabled={busy || splitSaveAs(saveAs).filename === ""} onClick={submit}>
                {busy ? "Making the zip…" : "Download"}
              </Button>
            </DialogFooter>
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}

/** Choice is the two kinds of zip, and the content folders neither holds. */
function Choice({ site, release, rendered, busy, onChoose }: { site: Site; release: number; rendered: boolean; busy: boolean; onChoose: (served: boolean) => void }) {
  const folders = contentFolders(site);
  return (
    <div className="space-y-3">
      <fieldset className="space-y-2" disabled={busy}>
        <legend className="sr-only">What to download</legend>
        <label className="flex gap-2">
          <input type="radio" name="release-download" className="mt-1" checked={rendered} onChange={() => onChoose(true)} />
          <span>
            <span className="block text-sm font-medium">The pages as served</span>
            <span className="block text-xs text-muted-foreground">The HTML, CSS, images and fonts release {release} serves, byte for byte.</span>
          </span>
        </label>
        <label className="flex gap-2">
          <input type="radio" name="release-download" className="mt-1" checked={!rendered} onChange={() => onChoose(false)} />
          <span>
            <span className="block text-sm font-medium">The source files</span>
            <span className="block text-xs text-muted-foreground">Templates, layouts and data as they were published. Publishing this zip to a site makes the same pages.</span>
          </span>
        </label>
      </fieldset>
      {folders.length > 0 && (
        <Alert>
          <AlertDescription>
            Pages made from the content {folders.length === 1 ? "folder" : "folders"} <span className="font-mono">{folders.join(", ")}</span> are not part of a release, so they are not in the
            zip.
          </AlertDescription>
        </Alert>
      )}
    </div>
  );
}

/** Done is the zip filed: its name, size and folder, and what was left out. */
function Done({ site, done, onClose, onNavigate }: { site: Site; done: ReleaseExport; onClose: () => void; onNavigate: (path: string) => void }) {
  const left = done.left_out;
  return (
    <>
      <DialogHeader>
        <DialogTitle>Release {done.release} is in Resources</DialogTitle>
        <DialogDescription>{site.name}</DialogDescription>
      </DialogHeader>
      <Alert variant="success">
        <AlertTitle>
          {done.resource.filename} · {done.files.toLocaleString()} files · {formatBytes(done.resource.size_bytes)}
        </AlertTitle>
        <AlertDescription>Saved in {done.resource.path}. The download started; it is also in Resources to share or download again.</AlertDescription>
      </Alert>
      {left && left.pages > 0 && (
        <p className="text-xs text-muted-foreground">
          Left out: {left.pages.toLocaleString()} {left.pages === 1 ? "page" : "pages"} from the content {left.content_folders.length === 1 ? "folder" : "folders"}{" "}
          <span className="font-mono">{left.content_folders.join(", ")}</span>.
        </p>
      )}
      {done.served && <p className="text-xs text-muted-foreground">A site serves this folder, so everyone who can open that site can now open this zip.</p>}
      <DialogFooter>
        <Button variant="outline" onClick={() => onNavigate(`/resources/${done.resource.resource_id}`)}>
          Open in Resources
        </Button>
        <Button onClick={onClose}>Close</Button>
      </DialogFooter>
    </>
  );
}
