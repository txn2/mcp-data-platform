import { useState } from "react";
import { fetchZipLink, type DownloadExpiry } from "@/api/resources/links";
import type { Download } from "@/components/download/useDownload";
import type { DownloadProgress } from "@/lib/download";
import type { ResourceRoot } from "../scopes";
import type { Entry } from "./model";
import {
  copiedZipMessage,
  downloadZip,
  isTooLarge,
  leftOutNotice,
  selectionFileCount,
  tooManyMessage,
  zipFileName,
  zipSelection,
  type ZipNotice,
} from "./zipDownload";

/** The key the page's download runs a zip under, so a file's own Download tells the two apart. */
export const ZIP_KEY = "zip:selection";

/** Download and Copy link for several selected items (#3089). */
export interface ZipControls {
  /** Why the selection cannot be one download, null when it can. */
  tooMany: string | null;
  /** How far the zip's download has got, null when it is not running. */
  progress: DownloadProgress | null;
  /** Another download is running, and a click would start nothing. */
  blocked: string | null;
  /** The selected files the last zip of this selection left out. */
  notice: ZipNotice | null;
  start: () => void;
  copy: (expires: DownloadExpiry) => void;
  dismiss: () => void;
}

/** The selection's keys as one value, so a notice is shown only for the selection it was made for. */
function selectionKey(picked: Entry[]): string {
  return picked.map((e) => e.key).join("\n");
}

/** A value held for one selection: shown only while that selection is the one picked. */
interface Held<T> {
  key: string;
  value: T;
}

/** heldFor is a held value when it was made for this selection, null otherwise. */
function heldFor<T>(held: Held<T> | null, key: string): T | null {
  return held && held.key === key ? held.value : null;
}

/** zipBase is the folder the zip is made from: one folder picked is zipped as itself, named after it, its files at their paths inside it. */
function zipBase(picked: Entry[], path: string): string {
  const only = picked.length === 1 ? picked[0] : undefined;
  return only?.kind === "folder" ? only.path : path;
}

/** useZipDownload is the page's Download and Copy link over a selection of two or more items, or one folder (#3153). */
export function useZipDownload(
  root: ResourceRoot,
  path: string,
  picked: Entry[],
  download: Download,
  show: (message: string) => void,
): ZipControls {
  const [notice, setNotice] = useState<Held<ZipNotice> | null>(null);
  const [refused, setRefused] = useState<Held<string> | null>(null);
  const key = selectionKey(picked);
  // A refusal of the zip's size holds for this selection until it changes (#3153).
  const tooMany = tooManyMessage(selectionFileCount(picked)) ?? heldFor(refused, key);
  const refuse = (message: string) => setRefused({ key, value: message });
  const base = zipBase(picked, path);
  const mine = download.key === ZIP_KEY;
  const record = (n: ZipNotice | null) => setNotice(n ? { key, value: n } : null);
  return {
    tooMany,
    progress: mine ? download.progress : null,
    blocked: download.busy && !mine ? `${download.name} is downloading` : null,
    notice: heldFor(notice, key),
    start: () => {
      if (tooMany) return;
      setNotice(null);
      void download.run(zipFileName(base), downloadZip(zipSelection(root, base, picked), picked, record, refuse), ZIP_KEY);
    },
    copy: (expires) => {
      if (tooMany) {
        show(tooMany);
        return;
      }
      fetchZipLink(zipSelection(root, base, picked, expires))
        .then((link) => {
          record(leftOutNotice(link, picked));
          void navigator.clipboard?.writeText(link.url).catch(() => undefined);
          show(copiedZipMessage(link));
        })
        .catch((err: Error) => {
          if (isTooLarge(err.message)) refuse(err.message);
          show(`The link couldn't be made: ${err.message}`);
        });
    },
    dismiss: () => setNotice(null),
  };
}
