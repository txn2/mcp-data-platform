import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Folder } from "lucide-react";

import { apiFetchRaw } from "@/api/portal/client";
import { searchOwnFolders } from "@/api/sites/resourceFolders";
import { exportRelease, type Exported } from "@/api/sites/releases";
import { sitePath } from "@/api/sites/base";
import type { Site } from "@/api/sites/site";
import { DownloadStatus } from "@/components/download/DownloadStatus";
import { saveDownload, useDownload, type Download } from "@/components/download/useDownload";
import { Button } from "@/components/ui/button";
import { CheckField, RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { resourceFetchRaw } from "@/api/resources/client";
import { formatBytes } from "@/lib/format";
import type { PickSource } from "@/lib/picker";
import { plural, sayCount } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import type { DialogProps } from "../frame/dialogs";
import { FormSheet } from "../FormSheet";
import { quoted } from "../words";
import { inUse } from "./sayRelease";

type Kind = "web" | "source";
const NAME_MOST = 200;

const FOLDERS: PickSource = {
  word: ["folder", "folders"],
  placeholder: "Search your folders",
  search: async (text) => {
    const { items, total } = await searchOwnFolders(text);
    return { items: items.map((i) => ({ ...i, icon: Folder })), total };
  },
  create: { label: "New folder", make: (name) => ({ id: name.replace(/^\/+|\/+$/g, ""), name, icon: Folder }) },
};

const zipName = (site: string, number: number, kind: Kind) => `${site}-release-${number}${kind === "source" ? "-source" : ""}.zip`;

function nameProblem(name: string) {
  if (/[\\/]/.test(name)) return "A file name cannot contain a slash.";
  return name.trim() && !/\.zip$/i.test(name.trim()) ? "The name has to end with .zip." : "";
}

/** The folders of Resources whose pages are in no release, by their names. */
const contentFolders = (site: Site) => [...new Set(site.environments.flatMap((e) => (e.folders ?? []).filter((f) => f.content).map((f) => f.folder)))];

const readZip = (site: string, number: number, kind: Kind) => (signal?: AbortSignal) =>
  apiFetchRaw(sitePath(site, `/releases/${number}/download${kind === "source" ? "?source=true" : ""}`), { signal });

/** A release as one .zip file, on this computer and, when asked, in Resources too. */
export function DownloadSheet({ site, asked, onClose, onNavigate }: DialogProps) {
  const number = asked.release!;
  const [kind, setKind] = useState<Kind>("web");
  const [copy, setCopy] = useState(false);
  const [folder, setFolder] = useState<string | null>(null);
  const [typed, setTyped] = useState<string | null>(null);
  const name = typed ?? zipName(site.name, number, kind);
  const download = useDownload();
  const save = useMutation({ mutationFn: () => exportRelease(site.name, number, { path: folder!, filename: name.trim(), rendered: kind === "web" }) });
  const [started, setStarted] = useState(false);
  const served = site.environments.filter((e) => e.release === number).map((e) => e.name);
  const send = () => {
    if (!copy) {
      setStarted(true);
      void download.run(name, saveDownload(readZip(site.name, number, kind), name));
      return;
    }
    if (!folder || !name.trim() || nameProblem(name)) return;
    save.mutate(undefined, {
      onSuccess: ({ resource }) => {
        setStarted(true);
        if (resource) void download.run(resource.filename, saveDownload((signal) => resourceFetchRaw(`/${encodeURIComponent(resource.resource_id)}/content`, { signal }), resource.filename));
      },
    });
  };
  if (started) return <Done site={site} number={number} name={name} saved={save.data} download={download} onClose={onClose} onNavigate={onNavigate} />;
  return (
    <FormSheet title={`Download release ${sayCount(number)}`} about={inUse(served) || site.name} act="Download" acting="Creating the .zip file…" fault="The .zip file could not be created" dirty={copy || kind === "source"} busy={save.isPending} error={save.error} onSubmit={send} onClose={onClose}>
      <RadioField
        label="Files"
        value={kind}
        onChange={(v) => setKind(v as Kind)}
        options={[
          { value: "web", label: "Published website", help: "The pages, images and styles that visitors see." },
          { value: "source", label: "Source files", help: "The original files, including templates and data. You can publish them to another site." },
        ]}
      />
      <LeftOut folders={contentFolders(site)} />
      <CheckField label="Also save a copy in Resources" help="Saved in your personal files. It is private until you share it." value={copy} onChange={setCopy} />
      {copy && (
        <>
          <PickOneField label="Folder in My files" required missing="Select a folder." source={FOLDERS} known={folder ? [{ id: folder, name: folder, icon: Folder }] : []} value={folder} onChange={setFolder} />
          <Shown site={site} folder={folder} />
          <TextField label="File name" required missing="Enter a file name." max={NAME_MOST} value={name} onChange={setTyped} check={nameProblem} />
        </>
      )}
    </FormSheet>
  );
}

function LeftOut({ folders }: { folders: string[] }) {
  if (folders.length === 0) return null;
  return <p className="text-muted-foreground wrap-anywhere">Pages created from {folders.length === 1 ? "the folder" : "the folders"} {folders.join(", ")} are not included, because they are not part of a release.</p>;
}

/** The person's own folder can be one that visitors of the site open. */
function Shown({ site, folder }: { site: Site; folder: string | null }) {
  const me = useAuthStore((s) => s.user?.user_id);
  const mine = site.environments.flatMap((e) => e.folders ?? []).filter((f) => f.scope === "user" && f.scope_id === me);
  if (!folder || !mine.some((f) => folder === f.folder || folder.startsWith(`${f.folder}/`))) return null;
  return <Note tone="warn" title={`This folder is shown on the site ${quoted(site.name)}.`}>Everyone with access to the site will be able to open the .zip file.</Note>;
}

interface DoneProps extends Pick<DialogProps, "site" | "onClose" | "onNavigate"> {
  number: number;
  name: string;
  saved?: Exported;
  download: Download;
}

function sayProgress(download: Download): string {
  if (download.failure) return "The .zip file could not be downloaded";
  return download.saved ? "The .zip file was downloaded" : "The .zip file is downloading";
}

function Done({ site, number, name, saved, download, onClose, onNavigate }: DoneProps) {
  const copy = saved?.resource;
  const open = copy && (() => { onClose(); onNavigate(`/resources/${copy.resource_id}`); });
  return (
    <Sheet
      open
      kind="small"
      // Closing would stop a download that is still going on.
      busy={download.busy}
      onClose={onClose}
      title={sayProgress(download)}
      about={`Release ${sayCount(number)} of ${quoted(site.name)}`}
      footer={<>{open && <Button type="button" variant="outline" disabled={download.busy} onClick={open}>Open in Resources</Button>}<Button type="button" disabled={download.busy} onClick={onClose}>Close</Button></>}
    >
      <p className="wrap-anywhere"><b className="font-semibold">{copy?.filename ?? name}</b>{saved && <span className="block text-muted-foreground">{plural(saved.files, "file")}, {formatBytes(copy?.size_bytes ?? saved.bytes)}</span>}</p>
      {saved && <AboutCopy saved={saved} />}
      <DownloadStatus download={download} />
    </Sheet>
  );
}

function AboutCopy({ saved: { resource, left_out, served } }: { saved: Exported }) {
  const left = left_out?.pages ?? 0;
  return (
    <>
      {left > 0 && <p>{plural(left, "page")} created from folders in Resources {left === 1 ? "is" : "are"} not in the file.</p>}
      {resource && <p className="wrap-anywhere">A copy is in My files{resource.path && <>, in the folder {quoted(resource.path)}</>}.</p>}
      {served && <Note tone="warn" title="This folder is shown on a site">Everyone with access to the site will be able to open the .zip file.</Note>}
    </>
  );
}
