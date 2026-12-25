import { useEffect } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { create } from "zustand";

import { useNamesIn, type LibraryScope } from "@/api/portal/hooks/fileActions";
import { againFiles } from "@/api/portal/hooks/resourceList";
import { useUploadLimit } from "@/api/portal/hooks/uploadLimit";
import type { IndexPolicy } from "@/api/resources/types";
import { toast } from "@/lib/toast";
import { isShort, pathOf, type Picked, type UploadFile, type UploadRules } from "@/lib/upload";
import { UploadRun, useUpload, type SendFile, type Uploading } from "@/lib/uploadRun";
import { plural } from "@/lib/values";
import { displayNameFor, folderSegment, MAX_DISPLAY_NAME, sanitizeFilename } from "../bulk/names";
import { isIgnored, MAX_BATCH_FILES, targetPath } from "../bulk/plan";
import { sendFile, sendForm } from "../bulk/send";
import { typeFromName } from "../bulk/webImage";
import { pathProblem } from "../parts/pathRules";
import { nameOf, parentOf, type FilePlace } from "./place";

// Files on their way into a folder. They go on while the reader looks at other
// pages of the portal, so what is under way is kept here and not in a page.

export interface ForAll {
  tags: string[];
  description: string;
  /** "": what the rules of this platform say. */
  index: IndexPolicy | "";
}

export interface Into extends FilePlace {
  scope: LibraryScope;
  name: string;
  /** It was made for these files. */
  made?: boolean;
}

interface Job {
  open: boolean;
  /** Not chosen yet: files live in a folder. */
  into: Into | null;
  all: ForAll;
  /** Shared once they are there. */
  share: boolean;
  /** What has arrived. */
  sent: { id: string; name: string }[];
}

const NOTHING: ForAll = { tags: [], description: "", index: "" };
const IDLE: Job = { open: false, into: null, all: NOTHING, share: false, sent: [] };
export const hasForAll = ({ tags, description, index }: ForAll) => tags.length > 0 || description !== "" || index !== "";

export const useJob = create<Job>(() => IDLE);
export const setJob = (part: Partial<Job>) => useJob.setState(part);

const dirsOf = (path: string) => path.split("/").filter(Boolean).slice(0, -1);
/** The path a file gets: folders and names in the letters that addresses have. */
const tidy = (path: string) => [...dirsOf(path).map((d) => folderSegment(d) ?? ""), sanitizeFilename(nameOf(path)).filename ?? ""].join("/");
const SIGN = (n: number) => `-${n}`;

function whyNot(file: Picked, base: string): string {
  const path = pathOf(file);
  const { problem } = sanitizeFilename(nameOf(path));
  if (problem) return problem.replace(/\.$/, "");
  const odd = dirsOf(path).find((d) => folderSegment(d) === null);
  if (odd) return `Its folder “${odd}” has no letters or digits`;
  const deep = dirsOf(path).length > 0 && pathProblem(targetPath(base, parentOf(tidy(path))));
  return deep ? deep.replace(/\.$/, "") : "";
}

/** The name it is listed under: as it was written, unless it had to get a number. */
const shownName = (file: UploadFile) => (file.take === "both" ? nameOf(file.as) : Array.from(nameOf(pathOf(file))).slice(0, MAX_DISPLAY_NAME).join(""));

const send: SendFile = async (file, { as, signal, onProgress }) => {
  const { into, all } = useJob.getState();
  const name = shownName(file);
  const type = typeFromName(file.name);
  const form = sendForm({
    target: { scope_id: "", ...into!.scope },
    path: targetPath(into!.path, parentOf(as)),
    displayName: name,
    // A file cannot go without one.
    description: all.description || displayNameFor(name),
    tags: all.tags,
    index: all.index || undefined,
    filename: nameOf(as),
    file: file.file!,
    mimeType: type,
  });
  const done = await sendFile(form, onProgress, undefined, signal);
  if (!done.ok) throw done.status === 0 ? new TypeError(done.error) : new Error(done.error);
  if (done.id) setJob({ sent: [...useJob.getState().sent, { id: done.id, name }] });
  return done.outcome === "unchanged" ? "It is there already, and nothing in it has changed" : undefined;
};

const RULES: Pick<UploadRules, "maxCount" | "sign" | "tidy" | "taken" | "ignores"> = {
  maxCount: MAX_BATCH_FILES,
  sign: SIGN,
  tidy,
  taken: ["new", "both", "skip"],
  ignores: (f) => isIgnored(pathOf(f)),
};

const run = new UploadRun({ rules: { ...RULES, maxSize: Infinity }, send, atOnce: 4 });

/** Files are on their way, or some did not get there. */
export const isUnderWay = () => run.get().running;

/** Takes everything off, for the next upload. */
export function endJob() {
  run.clear();
  setJob(IDLE);
}

/** Opens the upload for a folder, or for one that is chosen then. */
export function startJob(into: Into | null, files: Picked[] = [], share = false) {
  if (!isUnderWay()) endJob();
  if (!isUnderWay()) setJob({ into, share });
  setJob({ open: true });
  if (files.length) run.add(files);
}

/** What is being uploaded, for the page that shows it. */
export function useFileUpload(): Uploading {
  const qc = useQueryClient();
  const maxSize = useUploadLimit();
  const into = useJob((j) => j.into);
  const there = useNamesIn(into ?? { library: "", path: "" }).data;
  const rules: UploadRules = { ...RULES, maxSize, there, refuse: (f) => whyNot(f, into?.path ?? "") };
  const onEnd = (files: UploadFile[]) => {
    againFiles(qc);
    const job = useJob.getState();
    if (job.open || files.some(isShort)) return;
    const n = files.filter((f) => f.state === "done").length;
    if (n) toast({ text: `${plural(n, "file")} uploaded to “${job.into?.name}”` });
    endJob();
  };
  const upload = useUpload({ rules, send, atOnce: 4, onEnd }, run);
  const { running } = upload.shown;
  useEffect(() => {
    if (!running) return;
    const ask = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", ask);
    return () => window.removeEventListener("beforeunload", ask);
  }, [running]);
  return upload;
}
