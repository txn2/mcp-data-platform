import { useMutation } from "@tanstack/react-query";

import { useSiteDone } from "@/api/sites/base";
import { takeOver, type BranchCheck } from "@/api/sites/branches";
import { rollBack } from "@/api/sites/environments";
import { releaseFileAddress, useTextIn } from "@/api/sites/releases";
import { DEV, type Site } from "@/api/sites/site";
import { AuthImg } from "@/components/AuthImg";
import { Button } from "@/components/ui/button";
import { CompareCode } from "@/components/ui/compare";
import { Loading, LoadingRows, NotLoaded, Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { canDraw } from "@/lib/file";
import { sayCount } from "@/lib/values";
import { baseOf, isTextFile } from "../files/kinds";
import { toFile, wordsOf, type Navigate } from "../words";

/** A file that both changed since the branch started: which version stays. */
export function CompareBothSheet({ site, check, path, onKeep, onClose, onNavigate }: { site: Site; check: BranchCheck; path: string; onKeep: () => void; onClose: () => void; onNavigate: Navigate }) {
  const done = useSiteDone(site.name);
  const gone = check.changes.find((c) => c.path === path)?.there === "removed";
  const take = useMutation({ mutationFn: () => takeOver(site.name, { paths: [path], all_unchanged: false, replace: true }) });
  const send = () => take.mutate(undefined, {
    onSuccess: () => {
      onClose();
      done(gone ? `${baseOf(path)} is deleted here too` : `${baseOf(path)} has the version of ${check.original} now`, () => rollBack(site.name, DEV, check.branch_release));
    },
  });
  return (
    <Sheet
      open
      wide
      onClose={onClose}
      title={path}
      about={`Changed in ${check.original} and in this branch`}
      busy={take.isPending}
      failure={take.error && <Note tone="error" title="The file was not copied">{wordsOf(take.error)}</Note>}
      footer={
        <>
          <Button type="button" variant="outline" disabled={take.isPending} onClick={onClose}>Cancel</Button>
          <Button type="button" variant="outline" wrap busy={take.isPending && "Copying…"} onClick={send}>{gone ? "Delete it here too" : `Use the version of ${check.original}`}</Button>
          <Button type="button" variant="outline" wrap disabled={take.isPending} onClick={onKeep}>Keep the branch’s version</Button>
        </>
      }
    >
      <Both check={check} path={path} />
      <p className="text-muted-foreground">To keep both changes, keep the branch’s version, then add the other change yourself.</p>
      <div><Button type="button" variant="outline" onClick={() => { onClose(); onNavigate(toFile(site.name, path)); }}>Open the file</Button></div>
    </Sheet>
  );
}

function Both({ check, path }: { check: BranchCheck; path: string }) {
  if (canDraw(path)) return <Pictures check={check} path={path} />;
  if (!isTextFile(path)) return <p>This kind of file cannot be compared here. Download it from both sites to compare it on your computer.</p>;
  return <Lines check={check} path={path} />;
}

function Lines({ check, path }: { check: BranchCheck; path: string }) {
  const change = check.changes.find((c) => c.path === path)!;
  // A file that is new on both sides was not there when the branch started.
  const before = useTextIn(check.original, change.there === "added" ? 0 : check.start_release, path);
  const there = useTextIn(check.original, change.there === "removed" ? 0 : check.original_release, path);
  const here = useTextIn(check.branch, check.branch_release, path);
  const parts = [before, there, here];
  if (parts.some((p) => p.isError)) return <NotLoaded what="The file" onRetry={() => parts.forEach((p) => void p.refetch())} />;
  if (before.data === undefined || there.data === undefined || here.data === undefined) return <Loading label="Loading the file"><LoadingRows rows={6} /></Loading>;
  return (
    <>
      <h3 className="font-semibold">Changes in {check.original}</h3>
      <CompareCode title={baseOf(path)} before={before.data} after={there.data} none="The text of the file is the same." />
      <h3 className="font-semibold">Changes in this branch</h3>
      <CompareCode title={baseOf(path)} before={before.data} after={here.data} none="The text of the file is the same." />
    </>
  );
}

function Pictures({ check, path }: { check: BranchCheck; path: string }) {
  const sides = [{ of: check.original, release: check.original_release }, { of: check.branch, release: check.branch_release }];
  return (
    <div className="grid grid-cols-[repeat(auto-fit,minmax(13rem,1fr))] gap-3">
      {sides.map((s) => (
        <figure key={s.of} className="grid min-w-0 content-start gap-1">
          <figcaption className="wrap-anywhere text-muted-foreground">{s.of}, release {sayCount(s.release)}</figcaption>
          <div className="grid place-items-center rounded-md border bg-muted p-2"><AuthImg src={releaseFileAddress(s.of, s.release, path)} alt={`${baseOf(path)} in ${s.of}`} className="max-h-[50dvh] max-w-full object-contain" /></div>
        </figure>
      ))}
    </div>
  );
}
