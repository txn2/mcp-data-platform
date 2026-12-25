import { useFileUses } from "@/api/sites/files";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { plural, sayCount } from "@/lib/values";
import { PageLink } from "../parts";
import { toFile, type Navigate } from "../words";

/** The pages that change with a file. */
export function UsesSheet({ site, path, onNavigate, onClose }: { site: string; path: string; onNavigate: Navigate; onClose: () => void }) {
  const read = useFileUses(site, path);
  const total = read.data?.total ?? 0;
  const pages = read.data?.pages ?? [];
  return (
    <Sheet open kind="small" title={read.data ? `${plural(total, "page uses", "pages use")} this file` : "Pages that use this file"} about={<span className="wrap-anywhere">{path}</span>} dirty={false} onClose={onClose} footer={<Button type="button" onClick={onClose}>Close</Button>}>
      {read.isLoading && <Loading label="Looking for the pages"><LoadingRows rows={4} /></Loading>}
      {read.isError && <NotLoaded small what="The pages" onRetry={() => void read.refetch()} />}
      <ul>{pages.map((p) => <li key={p.path} className="border-b py-1.5 last:border-b-0"><PageLink to={toFile(site, p.path)} onNavigate={onNavigate}><span className="wrap-anywhere">{p.path}</span></PageLink>{p.title && <span className="block text-muted-foreground wrap-anywhere">{p.title}</span>}</li>)}</ul>
      {total > pages.length && <p className="text-muted-foreground">and {sayCount(total - pages.length)} more</p>}
    </Sheet>
  );
}
