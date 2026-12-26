import type { ReactNode } from "react";

import { SectionCard } from "@/components/patterns/SectionCard";
import { LoadingRows, NotLoaded } from "@/components/ui/say";

interface Read<T> {
  data: T | undefined;
  isPending: boolean;
  refetch: () => unknown;
}

/** Goes to a part of the page. It takes the cursor, so that the keyboard goes on from there. */
export function goToPart(id: string) {
  const part = document.getElementById(id);
  part?.focus({ preventScroll: true });
  part?.scrollIntoView({ block: "start" });
}

/** One part of the page, which is read and fails by itself. */
export function Part<T>({ id, title, about, action, query, rows, children }: {
  id: string;
  title: ReactNode;
  about?: ReactNode;
  action?: ReactNode;
  query: Read<T>;
  /** How many lines it will about have. */
  rows: number;
  children: (data: T) => ReactNode;
}) {
  const { data } = query;
  return (
    <SectionCard id={id} tabIndex={-1} title={title} action={action} className="scroll-mt-4 outline-none">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        {about && <p className="text-muted-foreground">{about}</p>}
        {data !== undefined && children(data)}
        {data === undefined && (query.isPending ? <LoadingRows rows={rows} /> : <NotLoaded small what="These settings" onRetry={() => void query.refetch()} />)}
      </div>
    </SectionCard>
  );
}
