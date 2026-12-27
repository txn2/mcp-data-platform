import { useEffect, useState } from "react";
import { Eye, Folder, Library, Trash2, Upload as UploadIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { ChoiceRow } from "@/components/ui/choice-row";
import { FileList, StoredFileLine, type StoredFile } from "@/components/ui/file";
import { Upload, type UploadProps } from "@/components/ui/upload";
import { useFileDrop } from "@/components/ui/upload-area";
import { UploadField, type UploadFieldProps } from "@/components/ui/upload-field";
import { plural } from "@/lib/values";
import type { Picked, UploadRules } from "@/lib/upload";
import { useUpload, type SendFile, type UploadRun } from "@/lib/uploadRun";
import { LONG_NAME, type GalleryEntry } from "../types";

const KB = 1024;
const MB = KB * KB;
const GB = MB * KB;
const NOW = new Date(2026, 11, 23, 16, 0);
const at = (minutes: number) => new Date(NOW.getTime() - minutes * 60_000);

const THERE: StoredFile[] = [
  { name: "harbor-street-front.jpg", size: 2.4 * MB, by: "Lena Fischer", at: at(3000), version: 3 },
  { name: "old-mill-front.jpg", size: 1.9 * MB, by: "Lena Fischer", at: at(3010) },
  { name: "returns-policy.pdf", size: 480 * KB, by: "Marcus Webb", at: at(90_000), version: 2 },
  { name: "store-list.csv", size: 12 * KB, by: "Priya Shah", at: at(300), version: 14 },
];
const LONG_FILE = `${LONG_NAME}.xlsx`;

const RESOURCES: UploadRules = {
  maxSize: GB,
  maxCount: 5000,
  there: THERE.map((f) => f.name),
  taken: ["new", "both", "skip"],
  tidy: (n) => n.trim().toLowerCase().replace(/ /g, "-"),
  sign: (n) => `-${n}`,
};
const SITE: UploadRules = { maxSize: 64 * MB, maxCount: 20_000, there: ["index.html", "styles/site.css", "img/logo.svg"], taken: ["new", "skip"] };
const FORM: UploadRules = { maxSize: 10 * MB, maxCount: 5, endings: ["jpg", "jpeg", "png", "heic", "pdf"], endingsSay: "photos and PDF files" };
const CERT = { maxSize: MB, endings: ["pem", "crt"], endingsSay: "a .pem or .crt file" };

const PICKED: Picked[] = [
  { name: "harbor-street-front.jpg", size: 2.6 * MB },
  { name: "store-list.csv", size: 13 * KB },
  { name: "station-square-front.jpg", size: 2.2 * MB },
  { name: "opening-hours.pdf", size: 310 * KB },
  { name: "tour-of-the-new-store.mp4", size: 2.4 * GB },
  { name: "Notes for Lena.txt", size: 0 },
];
const DAMAGE: Picked[] = [{ name: "IMG_4012.jpg", size: 3.4 * MB }, { name: "receipt.pdf", size: 220 * KB }, { name: "letter.docx", size: 40 * KB }];
const MANY: Picked[] = Array.from({ length: 200 }, (_, i) => ({ name: `store-${String(i + 30).padStart(3, "0")}.jpg`, size: MB + i * 21_000 }));

type End = "arrives" | "fails" | "hangs";

/** What a server would do with each file. One that hangs stays where it is, to be looked at. */
function server(end: (name: string) => End, ms = 0): SendFile {
  const tried = new Set<string>();
  return (file, { onProgress, signal }) => new Promise<void>((done, fail) => {
    signal.addEventListener("abort", () => fail(new Error("Stopped")));
    // A file that failed arrives when it is sent again.
    const what = tried.has(file.id) ? "arrives" : end(file.name);
    tried.add(file.id);
    if (what === "hangs") return onProgress(0.4);
    if (!ms) return what === "fails" ? fail(new TypeError("Failed to fetch")) : done();
    let share = 0;
    const step = setInterval(() => {
      share += 0.25;
      onProgress(share);
      if (share < 1) return;
      clearInterval(step);
      if (what === "fails") fail(new TypeError("Failed to fetch"));
      else done();
    }, ms);
  });
}

interface DemoProps extends Partial<Omit<UploadProps, "upload">> {
  rules?: UploadRules;
  first?: Picked[];
  send?: SendFile;
  then?: (run: UploadRun) => void;
}

const PLACES = [
  { name: "Harbor Street", detail: "The top level", icon: Library, depth: 0 },
  { name: "contracts", icon: Folder, depth: 1 },
  { name: "signed", icon: Folder, depth: 2 },
  { name: "a folder with a name that is much longer than there is room for on a phone or in a narrow window", icon: Folder, depth: 1 },
];

function Places() {
  const [at, setAt] = useState("contracts");
  return (
    <fieldset className="max-w-md rounded-md border">
      <legend className="sr-only">Where the files go</legend>
      {PLACES.map((p) => <ChoiceRow key={p.name} {...p} group="places" checked={at === p.name} onPick={() => setAt(p.name)} />)}
    </fieldset>
  );
}

const ARRIVES = server(() => "arrives", 120);
const start = (run: UploadRun) => run.start();

function Demo({ rules = RESOURCES, first = [], send = ARRIVES, then, onDone, ...props }: DemoProps) {
  const upload = useUpload({ rules, send });
  const { run } = upload;
  // It is set up once, also where React draws everything twice: what a person does after that stays.
  const [setUp] = useState(() => () => {
    const soon = setTimeout(() => {
      if (first.length) run.add(first);
      then?.(run);
    });
    return () => clearTimeout(soon);
  });
  useEffect(setUp, [setUp]);
  return <Upload title="Add files to Photos" folders versions doneLabel="Show them in the folder" upload={upload} onDone={onDone ?? (() => run.clear())} {...props} />;
}

/** A page of a folder: files dropped anywhere on it are taken, and land in the list. */
function FolderPage() {
  const [files, setFiles] = useState(THERE);
  const [open, setOpen] = useState(false);
  const upload = useUpload({
    rules: { ...RESOURCES, there: files.map((f) => f.name) },
    send: ARRIVES,
    onEnd: (all) => setFiles((was) => {
      const landed = all.filter((f) => f.state === "done").map((f): StoredFile => ({ name: f.as, size: f.size, by: "You", at: NOW, version: (was.find((w) => w.name === f.as)?.version ?? 0) + 1 }));
      return [...landed, ...was.filter((w) => !landed.some((l) => l.name === w.name))];
    }),
  });
  const { over, drop } = useFileDrop((picked) => {
    setOpen(true);
    upload.run.add(picked);
  });
  const close = () => {
    upload.run.clear();
    setOpen(false);
  };
  return (
    <div {...drop} data-testid="folder-page" className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
      <div className="flex items-center gap-2">
        <h3 className="flex-1 text-base font-semibold">Photos</h3>
        {!open && <Button onClick={() => setOpen(true)}><UploadIcon aria-hidden />Upload</Button>}
      </div>
      {(open || over) && <Upload title="Add files to Photos" folders versions over={over} doneLabel="Show them in the folder" upload={upload} onDone={close} />}
      <section className="rounded-lg border bg-card p-3.5"><h4 className="mb-1 font-semibold">{plural(files.length, "file")}</h4><Stored files={files} /></section>
    </div>
  );
}

const none = () => {};

function Stored({ files, readOnly }: { files: StoredFile[]; readOnly?: boolean }) {
  return (
    <FileList label="Files">
      {files.map((f) => (
        <StoredFileLine
          key={f.name}
          file={f}
          now={NOW}
          onOpen={none}
          onDownload={none}
          actions={readOnly ? undefined : [{ id: "look", label: "Preview", icon: Eye, onSelect: none }, { id: "new", label: "Upload a new version…", icon: UploadIcon, onSelect: none }]}
          destructive={readOnly ? undefined : [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: none }]}
        />
      ))}
    </FileList>
  );
}

function Certificate({ first = null, ...props }: Partial<UploadFieldProps> & { first?: Picked | null }) {
  const [value, setValue] = useState<Picked | null>(first);
  return <UploadField label="Certificate of the server" help="Needed only when the warehouse uses its own." rules={CERT} value={value} onChange={setValue} {...props} />;
}

const SAVED: StoredFile = { name: "warehouse-ca.pem", size: 4.1 * KB };
const NEXT: Picked = { name: "warehouse-ca-2027.pem", size: 4.3 * KB };

export const filesAndUpload: GalleryEntry = {
  id: "files-and-upload",
  title: "Files and upload",
  covers: ["choice-row", "file", "upload", "upload-area", "upload-field", "upload-list"],
  use: "Upload is for files that become things of their own: resources, site files, photos on a form. Spread useFileDrop on the page, so files can be dropped anywhere on it. UploadField is for one file that is an answer among others: a certificate, a schema. ChoiceRow is one of a list to choose from, such as the place files go to. StoredFileLine is for a file wherever files are listed: a folder, what a run wrote, what is attached.",
  avoid: "Do not start sending when files are chosen: a taken name would replace something before anyone saw it. Do not use one bar for all files, which hides the one that is stuck.",
  specimens: [
    { name: "A folder and its files", show: () => <FolderPage /> },
    { name: "One place to choose", show: () => <Places /> },
    { name: "Nothing chosen", show: () => <Demo /> },
    { name: "Files held over it", show: () => <Demo over /> },
    { name: "Chosen, with names that are taken", show: () => <Demo first={PICKED} /> },
    { name: "Under way", show: () => <Demo first={PICKED} send={server((n) => (n.startsWith("station") ? "hangs" : "arrives"))} then={start} /> },
    { name: "Offline", show: () => <Demo first={PICKED} send={server(() => "hangs")} then={(run) => { run.start(); run.setOffline(true); }} /> },
    { name: "One did not arrive", show: () => <Demo first={PICKED} send={server((n) => (n === "store-list.csv" ? "fails" : "arrives"))} then={start} /> },
    { name: "All arrived", show: () => <Demo first={PICKED.slice(0, 4)} send={server(() => "arrives")} then={start} /> },
    { name: "No room", show: () => <Demo rules={{ ...RESOURCES, room: 2.1 * MB }} first={PICKED} /> },
    { name: "200 files", show: () => <Demo first={MANY} /> },
    { name: "The longest name, and one file", show: () => <Demo first={[{ name: LONG_FILE, size: GB }]} /> },
    { name: "Files of a site", show: () => <Demo title="Upload to staging" versions={false} doneLabel="Close" rules={SITE} first={[{ name: "index.html", size: 8900 }, { name: "site.css", path: "styles/site.css", size: 14_300 }, { name: "harbor-street.jpg", path: "img/harbor-street.jpg", size: 410 * KB }]} /> },
    { name: "Photos on a form", show: () => <Demo title="Photos of the damage" folders={false} form camera rules={FORM} first={DAMAGE} onSendWithout={none} /> },
    { name: "A form with nothing chosen", show: () => <Demo title="Photos of the damage" folders={false} form camera rules={FORM} onSendWithout={none} /> },
    { name: "One file: nothing chosen", show: () => <Certificate required /> },
    { name: "One file: chosen, and one in use", show: () => <Certificate first={NEXT} saved={SAVED} /> },
    { name: "One file: in use", show: () => <Certificate saved={SAVED} /> },
    { name: "One file: refused", show: () => <Certificate first={{ name: "photo.jpg", size: 2 * MB }} /> },
    { name: "One file: could not be saved", show: () => <Certificate first={{ name: `${LONG_NAME}.pem`, size: 4100 }} error="It could not be saved: the connection dropped" onAgain={none} /> },
    { name: "One file: off", show: () => <Certificate saved={SAVED} reason="Only people who may edit connections can change it." /> },
    { name: "Files to read only, with the longest name", show: () => <Stored readOnly files={[THERE[2]!, { name: LONG_FILE, size: 88 * MB, by: "Priya Shah", at: at(2000) }]} /> },
  ],
};
