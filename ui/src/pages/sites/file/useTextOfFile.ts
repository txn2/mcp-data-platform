import { useState } from "react";

import { changedSince } from "@/api/changes";
import { readFileText, saveFile, useNewestRelease, type FileText } from "@/api/sites/files";
import { combine, type Combined } from "./combine";

/** Why it could not be saved, where that is not a sentence of the server. */
export type Trouble =
  | { is: "changed"; by: string; at?: string; text: string; release: number; combined: Combined }
  | { is: "deleted"; by: string; release: number }
  | { is: "lost" };

const statusOf = (e: unknown) => (e as { status?: number } | null)?.status;

const STARTS: Record<string, string> = {
  html: "<!doctype html>\n<html lang=\"en\">\n<head>\n  <title>New page</title>\n</head>\n<body>\n  <h1>New page</h1>\n  <p></p>\n</body>\n</html>\n",
  json: "{\n}\n",
};
export const startText = (path: string) => STARTS[path.split(".").pop() ?? ""] ?? "";

/**
 * The text a person writes, the text it started from, and what somebody else
 * did to the file in the meantime. When theirs is only a release that leaves
 * this file alone, the change is saved on top of it without a word.
 */
export function useTextOfFile(site: string, path: string, file: FileText | null, dev: number) {
  const [saved, setSaved] = useState(file?.body ?? "");
  const [base, setBase] = useState(file?.release ?? dev);
  const [text, setText] = useState(file?.body ?? startText(path));
  const [fresh, setFresh] = useState(file === null);
  const [trouble, setTrouble] = useState<Trouble | null>(null);
  const newest = useNewestRelease(site);

  /** Finds out what the other change was. Null when it left this file alone. */
  const look = async (other: { by?: string; at?: string }): Promise<{ trouble: Trouble | null; release: number }> => {
    const by = other.by ?? "";
    try {
      const now = await readFileText(site, path);
      if (!fresh && now.body === saved) return { trouble: null, release: now.release };
      return { trouble: { is: "changed", by, at: other.at, text: now.body, release: now.release, combined: combine(fresh ? "" : saved, text, now.body) }, release: now.release };
    } catch (e) {
      if (statusOf(e) !== 422) throw e;
      const release = await newest();
      return { trouble: fresh ? null : { is: "deleted", by, release }, release };
    }
  };

  const store = async (note: string, on: number): Promise<number> => {
    const r = await saveFile(site, { path, content: text, base: on, note });
    const number = r.release?.number ?? on + 1;
    setSaved(text);
    setBase(number);
    setFresh(false);
    setTrouble(null);
    return number;
  };

  /** Saves, and answers the release. Null when there is trouble to settle first. */
  const save = async (note: string): Promise<number | null> => {
    try {
      return await store(note, base);
    } catch (e) {
      if (statusOf(e) === 404 || statusOf(e) === 403) {
        setTrouble({ is: "lost" });
        return null;
      }
      const other = changedSince(e);
      if (!other) throw e;
      const found = await look(other);
      setBase(found.release);
      if (!found.trouble) return store(note, found.release);
      setTrouble(found.trouble);
      return null;
    }
  };

  /** Goes on from the version of the other person, with this text in the editor. */
  const settle = (next: string) => {
    if (trouble?.is !== "changed") return;
    setSaved(trouble.text);
    setFresh(false);
    setText(next);
    setTrouble(null);
  };

  return { text, setText, saved, base, fresh, dirty: fresh || text !== saved, trouble, save, settle, discard: () => setText(saved) };
}
export type TextOfFile = ReturnType<typeof useTextOfFile>;
