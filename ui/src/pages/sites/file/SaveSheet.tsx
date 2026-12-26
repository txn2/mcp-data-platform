import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import { siteKey } from "@/api/sites/base";
import { tryFile, type MakingFailure, type Saved } from "@/api/sites/files";
import type { Site } from "@/api/sites/site";
import { DEV } from "@/api/sites/site";
import { CompareCode } from "@/components/ui/compare";
import { Loading, Note } from "@/components/ui/say";
import { plural, sayCount } from "@/lib/values";
import { addressPath, baseOf, isPageFile } from "../files/kinds";
import { NoteField } from "../files/NoteField";
import { FormSheet } from "../FormSheet";
import { bareAddress, quoted, wordsOf } from "../words";
import { Failures } from "./FilePreview";
import type { TextOfFile } from "./useTextOfFile";

const FIRST = 5;

const failuresOf = (e: unknown) => (e as { body?: { failures?: MakingFailure[] } } | null)?.body?.failures;

const pageIn = (site: Site, path: string) => (isPageFile(path) && site.addresses[DEV] ? `${bareAddress(site.addresses[DEV])}${addressPath(path)}` : "");

/** What saving does to the pages, before it does it. */
export function SaveSheet({ site, path, file, onSaved, onLine, onClose }: { site: Site; path: string; file: TextOfFile; /** Null: somebody else was first, and the page says what to do. */ onSaved: (release: number | null) => void; onLine: (line: number) => void; onClose: () => void }) {
  const [note, setNote] = useState("");
  const [sending, setSending] = useState<"" | "busy" | Error>("");
  const deleted = file.trouble?.is === "deleted";
  const check = useQuery({ queryKey: [...siteKey(site.name), "file-try", path, file.base, file.text], queryFn: () => tryFile(site.name, { path, content: file.text, base: file.base }), retry: false, gcTime: 0, staleTime: Infinity });
  const failures = failuresOf(check.error) ?? [];
  const save = async () => {
    // A page that cannot be made would be refused: the reason and its line are in view.
    if (failures.length > 0) return;
    setSending("busy");
    try {
      onSaved(await file.save(note.trim()));
    } catch (e) {
      setSending(e instanceof Error ? e : new Error(wordsOf(e)));
    }
  };
  const go = (line: number) => { onClose(); onLine(line); };
  return (
    <FormSheet title={`Save ${quoted(baseOf(path))}`} about="The change is published to dev. Visitors do not see it yet." act="Save" acting="Saving…" fault="The file could not be saved" dirty={note !== ""} busy={sending === "busy"} error={sending instanceof Error && sending} onSubmit={() => void save()} onClose={onClose}>
      {check.isLoading && <Loading label="Checking the pages that use this file"><p>Checking the pages that use this file…</p></Loading>}
      {failures.length > 0 && <Failures failures={failures} path={path} onLine={go} />}
      {check.data && <Effect saved={check.data} path={path} fresh={file.fresh} address={pageIn(site, path)} />}
      {deleted ? <p>The file was deleted in the meantime. Saving creates it again.</p> : <CompareCode title="Your changes" before={file.fresh ? "" : file.saved} after={file.text} />}
      <NoteField value={note} onChange={setNote} />
    </FormSheet>
  );
}

const list = (paths: string[], total: number) => `${paths.slice(0, FIRST).join(", ")}${total > FIRST ? ` and ${sayCount(total - Math.min(FIRST, paths.length))} more` : ""}`;

/** The pages it makes, changes and deletes besides the file itself. */
function effectOf(saved: Saved, path: string) {
  const { removed = [], changed = [], added = [] } = saved.outputs ?? {};
  const others = [...changed, ...added].filter((p) => p !== path);
  const itself = isPageFile(path) ? 1 : 0;
  return { removed, others, total: Math.max(others.length, (saved.outputs_changed ?? 0) - removed.length - itself) };
}

function Effect({ saved, path, fresh, address }: { saved: Saved; path: string; fresh: boolean; address: string }) {
  const { removed, others, total } = effectOf(saved, path);
  return (
    <>
      {removed.length > 0 && <Note tone="warn" title={`${plural(removed.length, "page is", "pages are")} removed by this change.`}><p className="wrap-anywhere">{list(removed, removed.length)}</p></Note>}
      {fresh && <p className="wrap-anywhere">This creates the {address ? `page ${address}` : "file"}.</p>}
      {others.length > 0 && <Others paths={others} total={total} fresh={fresh} />}
      {!fresh && others.length + removed.length === 0 && <p>No other pages are affected.</p>}
      <Warnings of={saved.warnings ?? []} />
    </>
  );
}

function Others({ paths, total, fresh }: { paths: string[]; total: number; fresh: boolean }) {
  const words = fresh ? plural(total, "page is created", "pages are created") : plural(total, "page changes", "pages change");
  return <p className="wrap-anywhere"><b>{words}</b>, because {total === 1 ? "it uses" : "they use"} this file: {list(paths, total)}.</p>;
}

function Warnings({ of }: { of: NonNullable<Saved["warnings"]> }) {
  if (of.length === 0) return null;
  return <Note tone="warn" title={`${plural(of.length, "note")} about the pages`}><ul>{of.slice(0, FIRST).map((w, i) => <li key={i} className="wrap-anywhere">{w.file}{w.line && `, line ${w.line}`}: {w.message}</li>)}</ul></Note>;
}
