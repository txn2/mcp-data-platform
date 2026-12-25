import { useState } from "react";
import { FolderOpen, Package, X } from "lucide-react";

import { compareFiles, type Compared } from "@/api/sites/publish";
import { useSiteLimits, type SiteLimits } from "@/api/sites/siteList";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, Note, NotLoaded } from "@/components/ui/say";
import { PickFiles, useFileDrop } from "@/components/ui/upload-area";
import { useIsMobile } from "@/hooks/useIsMobile";
import { formatBytes } from "@/lib/format";
import type { Picked } from "@/lib/upload";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { wordsOf } from "../words";
import { readPicked, type LocalFiles } from "./localFiles";

const SOME = 3;

/** What was chosen on this computer, and what the server says of it. */
export interface Chosen {
  reading: boolean;
  files?: LocalFiles;
  compared?: Compared;
  /** It could not be read, or not compared. */
  failed?: { what: "read" | "compare"; why: string };
}
export const NOTHING: Chosen = { reading: false };

/** Reads what was picked, and asks what a release of it would change. */
export function useChosen(site: string) {
  const limits = useSiteLimits().data?.limits;
  const [chosen, setChosen] = useState<Chosen>(NOTHING);
  const compare = async (files: LocalFiles) => {
    setChosen({ reading: true, files });
    try {
      setChosen({ reading: false, files, compared: await compareFiles(site, files.files.map(({ path, sha256, size }) => ({ path, sha256, size }))) });
    } catch (e) {
      setChosen({ reading: false, files, failed: { what: "compare", why: wordsOf(e) } });
    }
  };
  const take = async (picked: Picked[]) => {
    setChosen({ reading: true });
    try {
      await compare(await readPicked(picked, limits));
    } catch (e) {
      setChosen({ reading: false, failed: { what: "read", why: wordsOf(e) } });
    }
  };
  return { chosen, limits, take, compare, clear: () => setChosen(NOTHING) };
}

/** Why these files cannot be published, or "". */
export function whyNot({ reading, files, compared, failed }: Chosen, phone: boolean): string {
  if (reading) return "Wait until the files are read.";
  if (!files) return phone ? "Choose a .zip file." : "Choose a folder or a .zip file.";
  if (failed) return "These files could not be compared yet.";
  return compared?.problems.length ? "These files cannot be published. The reason is below." : "";
}

const sayLimits = (l?: SiteLimits) => (l ? `Up to ${plural(l.max_release_files, "file")}, ${formatBytes(l.max_file_bytes)} for each file, ${formatBytes(l.max_release_bytes)} together` : "");

interface ZoneProps {
  chosen: Chosen;
  limits?: SiteLimits;
  onTake: (files: Picked[]) => void;
}

export function FilesZone({ onCompare, onClear, ...props }: ZoneProps & { onCompare: (files: LocalFiles) => void; onClear: () => void }) {
  const { files, reading, failed, compared } = props.chosen;
  if (!files) return <Choose {...props} />;
  const Sign = files.zip ? Package : FolderOpen;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <div className="flex items-center gap-2.5 rounded-md border bg-muted px-3 py-2">
        <Sign aria-hidden className="size-4.5 shrink-0" />
        <span className="min-w-0 flex-1"><b className="font-medium wrap-anywhere">{files.name}</b><span className="block text-muted-foreground">{plural(files.files.length, "file")}, {formatBytes(files.files.reduce((n, f) => n + f.size, 0))}</span></span>
        <Button type="button" variant="link" aria-label={`Remove ${files.name}`} onClick={onClear}><X aria-hidden />Remove</Button>
      </div>
      {reading && <Loading label="Comparing the files with the current release"><LoadingRows rows={2} /></Loading>}
      {failed && <NotLoaded small what="The comparison with the current release" onRetry={() => onCompare(files)} />}
      {compared && <Difference compared={compared} />}
    </div>
  );
}

function Choose({ chosen: { reading, failed }, limits, onTake }: ZoneProps) {
  const phone = useIsMobile();
  const { over, drop } = useFileDrop(onTake, reading);
  const hint = `${phone ? "" : "Or drop a folder or a .zip file here. "}${sayLimits(limits)}`;
  return (
    <div className="grid gap-2">
      <div {...drop} className={cn("grid justify-items-center gap-2 rounded-md border border-dashed border-input px-3.5 py-5 text-center", over && "border-primary bg-selected")}>
        {reading
          ? <Loading label="Reading the files"><p>Reading the files…</p></Loading>
          : <div className="flex flex-wrap items-center justify-center gap-2">
            {!phone && <PickFiles folder onFiles={onTake}><FolderOpen aria-hidden />Choose a folder</PickFiles>}
            <PickFiles accept=".zip" onFiles={onTake}><Package aria-hidden />Choose a .zip file</PickFiles>
          </div>}
        <p className="text-muted-foreground">{over ? "Let go to add them" : hint}</p>
      </div>
      {phone && <p className="text-muted-foreground">Most phones cannot send a folder. A .zip file works.</p>}
      {failed && <Note tone="error" title="The files could not be read">{failed.why}</Note>}
    </div>
  );
}

const parts = (c: Compared) => [c.changed.total > 0 && `${plural(c.changed.total, "file")} changed`, c.new.total > 0 && `${sayCount(c.new.total)} new`].filter(Boolean).join(", ");

function Difference({ compared: c }: { compared: Compared }) {
  if (c.problems.length > 0) {
    return (
      <Note tone="error" title="These files cannot be published">
        <ul>{c.problems.slice(0, SOME).map((p) => <li key={`${p.path}${p.reason}`} className="wrap-anywhere">{p.path && <b>{p.path}: </b>}{p.reason}</li>)}</ul>
        {c.problems_total > SOME && <p>And {sayCount(c.problems_total - SOME)} more.</p>}
      </Note>
    );
  }
  return (
    <>
      {!c.has_start && <Note tone="warn" title="There is no file “index.html”.">Visitors who open the address of the site will see “Not found”.</Note>}
      {c.release > 0 && <p>Compared with release {sayCount(c.release)}: {parts(c) || "no file is different"}.</p>}
      {c.missing.total > 0 && <Missing missing={c.missing} release={c.release} />}
    </>
  );
}

/** Files that visitors can open now and could not open any more. */
function Missing({ missing, release }: { missing: Compared["missing"]; release: number }) {
  const [all, setAll] = useState(false);
  const shown = missing.first.slice(0, all ? undefined : SOME);
  const one = missing.total === 1;
  return (
    <Note tone="warn" title={`${plural(missing.total, "file")} of release ${sayCount(release)} ${one ? "is" : "are"} not among these files.`}>
      <p>The new release will not have {one ? "it" : "them"}.</p>
      <ul className="max-h-60 list-disc overflow-y-auto pl-4.5">{shown.map((p) => <li key={p} className="wrap-anywhere">{p}</li>)}{all && missing.total > shown.length && <li>and {sayCount(missing.total - shown.length)} more</li>}</ul>
      {missing.total > SOME && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : missing.first.length < missing.total ? `Show ${missing.first.length}` : `Show all ${missing.total}`}</Button>}
    </Note>
  );
}
