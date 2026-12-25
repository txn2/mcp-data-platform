import { useEffect, useRef, useState } from "react";

import type { WorkItem } from "@/api/portal/hooks/work";
import { useLatest } from "@/lib/useLatest";

const SHOWN_MS = 60_000;

/** Which items somebody else moved while the page was open. Each is said for a minute. */
export function useNews(items: WorkItem[] | undefined, isMine: (item: WorkItem) => boolean): ReadonlySet<string> {
  const seen = useRef<Map<string, WorkItem> | null>(null);
  const [news, setNews] = useState<ReadonlySet<string>>(new Set());
  const own = useLatest(isMine);
  useEffect(() => {
    if (!items) return;
    const was = seen.current;
    seen.current = new Map(items.map((x) => [x.id, x]));
    if (!was) return;
    const moved = items.filter((x) => was.has(x.id) && was.get(x.id)!.state !== x.state && !own.current(x)).map((x) => x.id);
    if (moved.length === 0) return;
    setNews((all) => new Set([...all, ...moved]));
    setTimeout(() => setNews((all) => new Set([...all].filter((id) => !moved.includes(id)))), SHOWN_MS);
  }, [items, own]);
  return news;
}
