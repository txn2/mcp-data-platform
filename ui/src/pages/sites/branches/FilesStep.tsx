import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { FileText, TriangleAlert } from "lucide-react";

import { useSiteDone } from "@/api/sites/base";
import { takeOver, type BranchCheck, type OriginalChange } from "@/api/sites/branches";
import { rollBack } from "@/api/sites/environments";
import { DEV, type Site } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { plural, sayCount } from "@/lib/values";
import { baseOf } from "../files/kinds";
import { Quiet } from "../parts";
import { wordsOf, type Navigate } from "../words";
import { CompareBothSheet } from "./CompareBothSheet";
import { inBoth, isOpen, type KeptFiles } from "./openItems";
import { FIRST_ROWS, goToStep, Of, ShowFinished, ShowMore, Step } from "./Step";

const STEP = "files-step";
const THERE = { changed: "Changed", added: "Added", removed: "Deleted" };

function titleOf(check: BranchCheck, open: number): string {
  if (check.changes_total === 0) return `No changes in ${check.original}`;
  return open ? `${plural(open, "file")} changed in ${check.original}` : `The branch has all changes from ${check.original}`;
}

/** Step 1: the files the original changed since the branch started. */
export function FilesStep({ site, check, kept, may, onNavigate }: { site: Site; check: BranchCheck; kept: KeptFiles; may: boolean; onNavigate: Navigate }) {
  const [all, setAll] = useState(false);
  const [shown, setShown] = useState(FIRST_ROWS);
  const [comparing, setComparing] = useState<OriginalChange | null>(null);
  const done = useSiteDone(site.name);
  const copy = useMutation({ mutationFn: (paths: string[] | "all") => takeOver(site.name, paths === "all" ? { paths: [], all_unchanged: true, replace: false } : { paths, all_unchanged: false, replace: false }) });
  const open = check.changes.filter((c) => isOpen(c, kept.paths));
  const easy = open.filter((c) => !inBoth(c));
  const rows = all ? check.changes : open;
  const { original } = check;
  const take = (paths: string[] | "all") => copy.mutate(paths, {
    onSuccess: (r) => {
      const n = r.copied.length + r.removed.length;
      const said = n === 1 ? `${baseOf(r.copied[0] ?? r.removed[0]!)} ${r.copied.length ? "copied" : "deleted in this branch"}` : `${plural(n, "file")} copied`;
      done(`${said}. dev of the branch now has release ${sayCount(r.release)}`, () => rollBack(site.name, DEV, check.branch_release));
      goToStep(STEP);
    },
  });
  const copying = copy.isPending ? copy.variables : undefined;
  const copyAll = may && easy.length > 1 && <Button type="button" busy={copying === "all" && `Copying ${plural(easy.length, "file")}…`} disabled={copy.isPending} onClick={() => take("all")}>Copy {plural(easy.length, "file")} here</Button>;
  return (
    <Step number={1} id={STEP} title={titleOf(check, open.length)} finished={open.length === 0} action={copyAll}>
      <FilesIntro check={check} open={open.length} may={may} />
      {copy.error && <Note tone="error" title="The files could not be copied">{wordsOf(copy.error)}</Note>}
      {rows.length > 0 && (
        <ul aria-label={`Files that changed in ${original}`} className="divide-y border-y">
          {rows.slice(0, shown).map((c) => <Row key={c.path} change={c} original={original} kept={kept} may={may} waiting={copy.isPending} copying={copying?.[0] === c.path} onCopy={() => take([c.path])} onCompare={() => setComparing(c)} />)}
        </ul>
      )}
      <ShowMore total={rows.length} shown={shown} onShown={setShown} />
      {check.changes_total > check.changes.length && <p className="text-muted-foreground">The first {sayCount(check.changes.length)} of {sayCount(check.changes_total)} files are listed. The rest appear after these are copied.</p>}
      <ShowFinished n={check.changes.length - open.length} word="file" shown={all} onShown={setAll} />
      {comparing && <CompareBothSheet site={site} check={check} path={comparing.path} onClose={() => setComparing(null)} onKeep={() => { kept.keep(comparing.path); setComparing(null); goToStep(STEP); }} onNavigate={onNavigate} />}
    </Step>
  );
}

function FilesIntro({ check: { changes_total, original }, open, may }: { check: BranchCheck; open: number; may: boolean }) {
  if (changes_total === 0) return <p>No changes in {original} since the branch started.</p>;
  return open > 0 && <p className="text-muted-foreground">If you do not copy these files, the release restores the old versions in {original}.{!may && ` Only people who can manage ${original} can copy the files.`}</p>;
}

function sayState(c: OriginalChange, original: string, kept: string[]): string {
  if (c.here === "same") return `The version from ${original} was copied to the branch`;
  if (kept.includes(c.path)) return "Branch version kept";
  return inBoth(c) ? `Changed in ${original} and in this branch` : `${THERE[c.there]} in ${original}`;
}

interface RowProps {
  change: OriginalChange;
  original: string;
  kept: KeptFiles;
  may: boolean;
  waiting: boolean;
  copying: boolean;
  onCopy: () => void;
  onCompare: () => void;
}

function Row(props: RowProps) {
  const { change: c, original, kept, may } = props;
  const clash = isOpen(c, kept.paths) && inBoth(c);
  const Icon = clash ? TriangleAlert : FileText;
  return (
    <li className="flex items-center gap-3 py-2">
      <Icon aria-hidden className={clash ? "size-4 shrink-0 text-warn" : "size-4 shrink-0 text-muted-foreground"} />
      <div className="min-w-0 flex-1">
        <span className="wrap-anywhere">{c.path}</span>
        <Quiet className="block">{sayState(c, original, kept.paths)}</Quiet>
      </div>
      {may && <Next {...props} />}
    </li>
  );
}

/** What can be done with one file next. */
function Next({ change: c, kept, waiting, copying, onCopy, onCompare }: RowProps) {
  const of = <Of path={c.path} />;
  if (!isOpen(c, kept.paths)) return c.here !== "same" && <Button type="button" variant="outline" onClick={() => kept.ask(c.path)}>Decide again{of}</Button>;
  if (inBoth(c)) return <Button type="button" variant="outline" disabled={waiting} onClick={onCompare}>Compare…{of}</Button>;
  const [act, acting] = c.there === "removed" ? ["Also delete here", "Deleting…"] : ["Copy here", "Copying…"];
  return <Button type="button" variant="outline" busy={copying && acting} disabled={waiting} onClick={onCopy}>{act}{of}</Button>;
}
