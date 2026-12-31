import { useState } from "react";

import { resourceFetchRaw } from "@/api/resources/client";
import { readPlace } from "@/api/portal/hooks/discussion";
import { useUploadLimit } from "@/api/portal/hooks/uploadLimit";
import { sendFile } from "@/pages/resources/bulk/send";
import { numbered } from "@/lib/file";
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
  /** What stood for it in the text while it was on its way. */
  held?: string;
}

/** What of a kept draft is still there. */
export const stillThere = (files: Ready[] = [], now = Date.now()): Ready[] => files.filter((f) => f.library || now - f.at < KEPT_MS);

/** A picture from the clipboard is always called image.png. The time tells one from the next. */
export function pastedName(file: File, now = new Date()): string {
  if (!/^image\.\w+$/.test(file.name) && file.name) return file.name;
  const stamp = new Date(now.getTime() - now.getTimezoneOffset() * 60_000).toISOString().slice(0, 19).replace("T", "-").replace(/:/g, "");
  return `picture-${stamp}.${(file.name || "image.png").split(".").pop()}`;
}

/**
 * Gives each file a name that no other upload of the message has: plan.pdf,
 * plan-2.pdf. The server numbers a name that is taken in the same way, but
 * refuses the second of two that arrive at the same time.
 */
export function ownNames(picked: Picked[], { ready, moving }: Pick<Attachments, "ready" | "moving">): Picked[] {
  const taken = new Set([...ready.filter((f) => !f.library), ...moving].map((f) => f.name));
  return picked.map((p) => {
    let name = p.name;
    for (let n = 2; taken.has(name); n++) name = numbered(p.name, n, (x) => `-${x}`);
    taken.add(name);
    return { ...p, name };
  });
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

let chosen = 0;

/** The files of the message that is being written about `page`. Only a page of a project takes any: "" for anything else. */
export function useAttachments(page: string, kept: Ready[] = []) {
  const [ready, setReady] = useState(() => stillThere(kept));
  const maxSize = useUploadLimit(page !== "");
  const [over, setOver] = useState(false);
  const send = async (f: UploadFile, { signal, onProgress }: { signal: AbortSignal; onProgress: (share: number) => void }) => {
    const done = await sendFile(uploadForm(page, f.file!, f.name), onProgress, undefined, signal);
    if (!done.ok || !done.id) throw new Error(done.error || "The file could not be added.");
    const { id } = done;
    setReady((was) => [...was, { id, name: f.name, size: f.size, at: Date.now(), held: f.held }]);
    up.run.remove(f.id);
  };
  const up = useUpload({ rules: { maxSize, maxCount: MOST_FILES }, send });
  const moving = up.shown.files.filter((f) => f.state !== "done");
  const forgetHere = (files: Ready[]) => void forget(page, files).catch(() => undefined);
  const room = Math.max(0, MOST_FILES - ready.length - moving.length);
  /** Uploads files. Returns the ones that are on their way now. */
  const add = (picked: Picked[]): UploadFile[] => {
    setOver(picked.length > room);
    // Each is an upload of its own, also a second one of the same name: only its path tells the list so.
    const taken = up.run.add(picked.slice(0, room).map((p) => ({ ...p, path: `${++chosen}/${p.name}` })));
    up.run.start();
    return taken;
  };
  /** Takes files the project has. Returns the ones that are with the message now. */
  const attach = (files: Ready[]): Ready[] => {
    const has = (f: Ready) => ready.some((r) => r.id === f.id);
    const more = files.filter((f) => !has(f));
    const taken = more.slice(0, room);
    setOver(more.length > room);
    setReady((was) => [...was, ...taken]);
    return files.filter((f) => has(f) || taken.includes(f));
  };
  return {
    ready,
    moving,
    /** More were chosen than one message can have. */
    over,
    busy: moving.some((f) => f.state === "sending" || f.state === "waiting"),
    failed: moving.some((f) => isShort(f) || f.state === "refused"),
    add,
    attach,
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
