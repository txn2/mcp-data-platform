import { usePageSearch, type PageRow } from "@/api/portal/hooks/projectPages";
import { Marked } from "@/components/ui/picker-item";
import { Button } from "@/components/ui/button";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import type { TreeNode } from "@/lib/treeOrder";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { keptIn, placeWords } from "./pageWords";

const MOST = 40;

const has = (text: string | undefined, q: string) => Boolean(text?.toLowerCase().includes(q.toLowerCase()));

/** Why a page was found, in the first place that says so. */
function where(p: PageRow, q: string, place: string): string {
  if (has(p.title, q)) return place;
  if (has(p.summary, q)) return p.summary!;
  if (p.passage) return `… ${p.passage} …`;
  const tag = p.tags?.find((t) => has(t, q));
  return tag ? `Tag: ${tag}` : place;
}

/** What is found in the names, the summaries, the tags and the text of all pages. */
export function PageFinds({ project, q, nodes, current, onOpen, onAll }: { project: string; q: string; nodes: TreeNode[]; current: string; onOpen: (id: string) => void; onAll: () => void }) {
  const found = usePageSearch(project, q);
  if (found.isError && !found.data) return <NotLoaded small what="The search" still="The page you are reading is right." onRetry={() => void found.refetch()} />;
  if (!found.data) return <LoadingRows rows={3} />;
  const { own, linked } = found.data;
  const n = own.length + linked.length;
  if (n === 0) {
    return (
      <div className="grid justify-items-start gap-1">
        <p role="status" className="text-muted-foreground wrap-anywhere">No page has “{q.slice(0, 60)}” in its name, its summary or its text.</p>
        <Button type="button" variant="link" className="-ml-1 px-1" onClick={onAll}>Show all pages</Button>
      </div>
    );
  }
  const rows = (pages: PageRow[], place: (p: PageRow) => string) => (
    <ul>
      {pages.slice(0, MOST).map((p) => (
        <li key={p.id}>
          <Button type="button" variant="ghost" wrap data-focus={`open-${p.id}`} aria-current={p.id === current ? "page" : undefined} onClick={() => onOpen(p.id)} className={cn("grid w-full grid-cols-[minmax(0,1fr)] justify-items-start gap-0.5 px-1.5 text-left font-normal", p.id === current && "bg-selected hover:bg-selected")}>
            <span className="font-medium wrap-anywhere"><Marked text={p.title} typed={q} /></span>
            <span className="line-clamp-2 text-xs text-muted-foreground wrap-anywhere"><Marked text={where(p, q, place(p))} typed={q} /></span>
          </Button>
        </li>
      ))}
    </ul>
  );
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1.5" aria-busy={found.isPlaceholderData}>
      <p role="status" className="text-xs text-muted-foreground">{plural(n, "page")}</p>
      {own.length > 0 && <><h3 className="text-xs font-semibold text-muted-foreground">This project</h3>{rows(own, (p) => placeWords(nodes, p.id))}</>}
      {own.length > MOST && <p className="text-xs text-muted-foreground">and {own.length - MOST} more. Type another letter.</p>}
      {linked.length > 0 && <><h3 className="text-xs font-semibold text-muted-foreground">From the rest of Knowledge</h3>{rows(linked, (p) => p.summary || `Kept in ${keptIn(p)}`)}</>}
    </div>
  );
}
