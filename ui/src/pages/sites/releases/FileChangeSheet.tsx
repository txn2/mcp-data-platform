import { releaseFileAddress, useTextIn, type ChangedFile } from "@/api/sites/releases";
import { AuthImg } from "@/components/AuthImg";
import { TEXT_INLINE_LIMIT } from "@/components/renderers/registry";
import { Button } from "@/components/ui/button";
import { CompareCode } from "@/components/ui/compare";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { canDraw } from "@/lib/file";
import { sayCount } from "@/lib/values";
import { baseOf, isTextFile } from "../files/kinds";
import type { Navigate } from "../words";
import { toFileIn } from "./Problems";

const HEAD = { added: (_: number, to: number) => `Added in release ${sayCount(to)}`, deleted: (_: number, to: number) => `Deleted in release ${sayCount(to)}`, changed: (from: number, to: number) => `Release ${sayCount(from)} compared with release ${sayCount(to)}` };

/** What changed in one file: two pictures beside each other, or the lines of its text. */
export function FileChangeSheet({ site, file: f, from, to, onClose, onNavigate }: { site: string; file: ChangedFile; from: number; to: number; onClose: () => void; onNavigate: Navigate }) {
  const drawn = canDraw(f.path);
  return (
    <Sheet open wide onClose={onClose} title={f.path} about={HEAD[f.change](from, to)} footer={<>{f.change !== "deleted" && <Button type="button" variant="outline" onClick={() => { onClose(); onNavigate(toFileIn(site, to, f.path)); }}>Open the file</Button>}<Button type="button" onClick={onClose}>Close</Button></>}>
      {drawn ? <Pictures site={site} file={f} from={from} to={to} /> : <Lines site={site} file={f} from={from} to={to} />}
    </Sheet>
  );
}

interface Change {
  site: string;
  file: ChangedFile;
  from: number;
  to: number;
}

function Pictures({ site, file: f, from, to }: Change) {
  const sides = [...(f.change === "added" ? [] : [from]), ...(f.change === "deleted" ? [] : [to])];
  return (
    <div className="grid grid-cols-[repeat(auto-fit,minmax(13rem,1fr))] gap-3">
      {sides.map((n) => (
        <figure key={n} className="grid min-w-0 content-start gap-1">
          <figcaption className="text-muted-foreground">Release {sayCount(n)}</figcaption>
          <div className="grid place-items-center rounded-md border bg-muted p-2"><AuthImg src={releaseFileAddress(site, n, f.path)} alt={`${baseOf(f.path)} in release ${n}`} className="max-h-[50dvh] max-w-full object-contain" /></div>
        </figure>
      ))}
    </div>
  );
}

const isSmall = (f: ChangedFile) => Math.max(f.size, f.size_before ?? 0) <= TEXT_INLINE_LIMIT;

function Lines({ site, file: f, from, to }: Change) {
  const small = isSmall(f);
  const readable = small && isTextFile(f.path, f.content_type);
  const before = useTextIn(site, f.change === "added" ? 0 : from, f.path, readable);
  const after = useTextIn(site, f.change === "deleted" ? 0 : to, f.path, readable);
  if (!readable) return <p>{small ? "This kind of file cannot be compared here." : "This file is too large to compare here."} Download it from both releases to compare it on your computer.</p>;
  const both = [before, after];
  if (both.some((r) => r.isError)) return <NotLoaded what="The file" onRetry={() => both.forEach((r) => void r.refetch())} />;
  if (before.data === undefined || after.data === undefined) return <Loading label="Loading the file"><LoadingRows rows={6} /></Loading>;
  return <CompareCode title={baseOf(f.path)} before={before.data} after={after.data} none="The text of the file is the same." />;
}
