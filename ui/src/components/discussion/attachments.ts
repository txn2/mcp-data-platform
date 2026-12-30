import { useState } from "react";

import { resourceFetchRaw } from "@/api/resources/client";
import { readPlace } from "@/api/portal/hooks/discussion";
import { useUploadLimit } from "@/api/portal/hooks/uploadLimit";
import { sendFile } from "@/pages/resources/bulk/send";
import { isShort, type Picked, type UploadFile } from "@/lib/upload";
import { useUpload } from "@/lib/uploadRun";

// The files of a message that is being written (#3595). Each is uploaded into
// the discussion's folder as soon as it is chosen, by the one way files get
// into Resources, and goes with the message when that is posted.

/** The most files one message can have. The server refuses more. */
export const MOST_FILES = 20;
/** What was uploaded and not posted is deleted after a day, so a kept draft stops naming it before. */
const KEPT_MS = 20 * 3_600_000;

/** A file that is ready to go with the message. */
export interface Ready {
  id: string;
  name: string;
  size: number;
  /** It was in Resources before, and stays there when it is taken out of the message. */
  library?: boolean;
  /** When it was uploaded. */
  at: number;
}

/** What of a kept draft is still there. */
export const stillThere = (files: Ready[] = [], now = Date.now()): Ready[] => files.filter((f) => f.library || now - f.at < KEPT_MS);

/** A picture from the clipboard is always called image.png. The time tells one from the next. */
export function pastedName(file: File, now = new Date()): string {
  if (!/^image\.\w+$/.test(file.name) && file.name) return file.name;
  const stamp = new Date(now.getTime() - now.getTimezoneOffset() * 60_000).toISOString().slice(0, 19).replace("T", "-").replace(/:/g, "");
  return `picture-${stamp}.${(file.name || "image.png").split(".").pop()}`;
}

/** The body of an upload. The page goes before the file, which the server streams where it finds it. */
export function uploadForm(page: string, file: File, name: string): FormData {
  const form = new FormData();
  form.set("discussion", page);
  form.set("display_name", name);
  form.set("file", file, name);
  return form;
}

/**
 * Takes files nobody will post out of Resources. One that stays is deleted
 * after a day. The same draft can be open in another tab and posted there, and
 * what was posted is not deleted here.
 */
export async function forget(page: string, files: Ready[]): Promise<void> {
  const uploaded = files.filter((f) => !f.library);
  if (uploaded.length === 0) return;
  const posted = new Set((await readPlace(page)).files.map((f) => f.resource_id));
  await Promise.all(uploaded.filter((f) => !posted.has(f.id)).map((f) => resourceFetchRaw(`/${encodeURIComponent(f.id)}`, { method: "DELETE" })));
}

/** The files of the message that is being written about `page`. Only a page of a project takes any: "" for anything else. */
export function useAttachments(page: string, kept: Ready[] = []) {
  const [ready, setReady] = useState(() => stillThere(kept));
  const maxSize = useUploadLimit(page !== "");
  const [over, setOver] = useState(false);
  const send = async (f: UploadFile, { signal, onProgress }: { signal: AbortSignal; onProgress: (share: number) => void }) => {
    const done = await sendFile(uploadForm(page, f.file!, f.name), onProgress, undefined, signal);
    if (!done.ok || !done.id) throw new Error(done.error || "The file could not be added.");
    const { id } = done;
    setReady((was) => [...was, { id, name: f.name, size: f.size, at: Date.now() }]);
    up.run.remove(f.id);
  };
  const up = useUpload({ rules: { maxSize, maxCount: MOST_FILES }, send });
  const moving = up.shown.files.filter((f) => f.state !== "done");
  const forgetHere = (files: Ready[]) => void forget(page, files).catch(() => undefined);
  const add = (picked: Picked[]) => {
    const room = Math.max(0, MOST_FILES - ready.length - moving.length);
    setOver(picked.length > room);
    if (room === 0) return;
    up.run.add(picked.slice(0, room).map((p) => ({ ...p, path: undefined })));
    up.run.start();
  };
  return {
    ready,
    moving,
    /** More were chosen than one message can have. */
    over,
    busy: moving.some((f) => f.state === "sending" || f.state === "waiting"),
    failed: moving.some((f) => isShort(f) || f.state === "refused"),
    add,
    attach: (files: Ready[]) => setReady((was) => [...was, ...files.filter((f) => !was.some((w) => w.id === f.id))].slice(0, MOST_FILES)),
    again: (id: string) => up.run.retry(id),
    /** Takes one out, wherever it is. */
    drop: (id: string) => {
      const file = ready.find((f) => f.id === id);
      setOver(false);
      if (file) {
        forgetHere([file]);
        setReady((was) => was.filter((f) => f.id !== id));
        return;
      }
      up.run.stop(id);
      up.run.remove(id);
    },
    /** The message was posted: its files are the discussion's now. */
    posted: () => setReady([]),
    /** The message was given up, and its files with it. */
    giveUp: () => {
      forgetHere(ready);
      up.run.stopAll();
      up.run.clear();
      setReady([]);
      setOver(false);
    },
  };
}

export type Attachments = ReturnType<typeof useAttachments>;
