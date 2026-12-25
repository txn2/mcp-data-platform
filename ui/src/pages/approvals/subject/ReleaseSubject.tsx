import { useState } from "react";
import { CornerUpRight, Undo2 } from "lucide-react";

import type { RequestPage } from "@/api/portal/hooks/requests";
import { useChangedRedirects } from "@/api/portal/hooks/requestSubject";
import { useTextIn, type ChangedFile } from "@/api/sites/releases";
import { Button } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { CompareCode } from "@/components/ui/compare";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { ChangedFiles } from "@/pages/sites/releases/ChangedFiles";

/** The files and redirects that a release changes on the site it would be put on. */
export function ReleaseSubject({ page: { status, request, facts } }: { page: RequestPage }) {
  const site = request.site_name ?? "";
  // Once it is there, it is what it would be compared with.
  const now = facts.done ? request.changes.approved_version || undefined : facts.now.version;
  const from = now && now !== request.version ? now : undefined;
  const [open, setOpen] = useState<string | null>(null);
  const link = (f: ChangedFile) => (from && f.change === "changed" && isText(f) ? <Button type="button" variant="link" className="h-auto min-h-0 px-0 text-left whitespace-normal wrap-anywhere max-md:min-h-11" onClick={() => setOpen(f.path)}>{f.path}</Button> : f.path);
  return (
    <DocumentCard title="Changes to the site">
      <ChangedFiles site={site} to={request.version} from={from} none={`No file is different from release ${from ?? "before it"}.`} failed={status === "pending" ? "Do not decide before you have seen it. You can look at the release itself." : undefined} link={link} />
      <Redirects site={site} from={from ?? 0} to={request.version} />
      {open && <FileChanges site={site} path={open} from={from} to={request.version} onClose={() => setOpen(null)} />}
    </DocumentCard>
  );
}

const isText = (f: ChangedFile) => !f.content_type || /^text\/|json|javascript|xml|svg/.test(f.content_type);

function Redirects({ site, from, to }: { site: string; from: number; to: number }) {
  const { data } = useChangedRedirects(site, from, to);
  const moves = [...(data?.redirects_added ?? []).map((r) => ({ ...r, word: "New redirect", icon: CornerUpRight })), ...(data?.redirects_removed ?? []).map((r) => ({ ...r, word: "Redirect removed", icon: Undo2 }))];
  if (moves.length === 0) return null;
  return (
    <ul aria-label="Redirects that are different">
      {moves.map(({ from: a, to: b, word, icon: Sign }) => (
        <li key={`${word} ${a}`} className="flex min-w-0 items-center gap-2 border-b py-1.5 last:border-b-0">
          <Sign aria-hidden className="size-3.75 shrink-0 text-muted-foreground" /><span className="min-w-0 flex-1 wrap-anywhere">{a} to {b}</span><span className="shrink-0 text-muted-foreground">{word}</span>
        </li>
      ))}
    </ul>
  );
}

/** One file as it is on the site, beside the same file in the release. */
function FileChanges({ site, path, from, to, onClose }: { site: string; path: string; from?: number; to: number; onClose: () => void }) {
  const was = useTextIn(site, from ?? 0, path);
  const now = useTextIn(site, to, path);
  const again = () => [was, now].filter((q) => q.isError).forEach((q) => void q.refetch());
  return (
    <Sheet open wide dirty={false} startAt="title" title={`What changed in ${path}`} onClose={onClose} footer={<Button type="button" onClick={onClose}>Close</Button>}>
      {was.isError || now.isError ? <NotLoaded what="What changed" onRetry={again} /> : was.data === undefined || now.data === undefined ? <Loading><LoadingRows /></Loading> : <CompareCode title={path} before={was.data} after={now.data} none="No line is different." />}
    </Sheet>
  );
}
