import { useState } from "react";
import { fetchZipLink, type DownloadExpiry } from "@/api/resources/links";
import type { Download } from "@/components/download/useDownload";
import type { DownloadProgress } from "@/lib/download";
import type { ResourceRoot } from "../scopes";
import type { Entry } from "./model";
import {
  copiedZipMessage,
  downloadZip,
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

/** useZipDownload is the page's Download and Copy link over a selection of two or more items. */
export function useZipDownload(
  root: ResourceRoot,
  path: string,
  picked: Entry[],
  download: Download,
  show: (message: string) => void,
): ZipControls {
  const [notice, setNotice] = useState<{
    key: string;
    notice: ZipNotice;
  } | null>(null);
  const key = selectionKey(picked);
  const tooMany = tooManyMessage(selectionFileCount(picked));
  const mine = download.key === ZIP_KEY;
  const record = (n: ZipNotice | null) => setNotice(n ? { key, notice: n } : null);
  return {
    tooMany,
    progress: mine ? download.progress : null,
    blocked: download.busy && !mine ? `${download.name} is downloading` : null,
    notice: notice?.key === key ? notice.notice : null,
    start: () => {
      if (tooMany) return;
      setNotice(null);
      void download.run(zipFileName(path), downloadZip(zipSelection(root, path, picked), picked, record), ZIP_KEY);
    },
    copy: (expires) => {
      if (tooMany) {
        show(tooMany);
        return;
      }
      fetchZipLink(zipSelection(root, path, picked, expires))
        .then((link) => {
          record(leftOutNotice(link, picked));
          void navigator.clipboard?.writeText(link.url).catch(() => undefined);
          show(copiedZipMessage(link));
        })
        .catch((err: Error) => show(`The link couldn't be made: ${err.message}`));
    },
    dismiss: () => setNotice(null),
  };
}
