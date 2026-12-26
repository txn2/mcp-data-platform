import { Loading } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";

const TABS = ["w-8", "w-14", "w-8", "w-14", "w-9"];
const STEPS = ["w-3/5", "w-2/5", "w-1/2", "w-3/5"];

/** The shape of the page of one automation while its code or the automation itself is loaded. */
export function PageShape() {
  return (
    <Loading label="Loading the automation">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <div className="grid gap-1.5 py-1.5"><Skeleton className="h-3 w-24" /><Skeleton className="mt-2.5 h-4.5 w-64 max-w-full" /><Skeleton className="mt-1 h-3 w-48" /></div>
        <div className="flex h-11.5 items-center gap-6 border-b px-2.75 md:h-9">{TABS.map((w, i) => <Skeleton key={i} className={`h-3 ${w}`} />)}</div>
        <Skeleton className="h-3 w-2/5" />
        <div className="mx-auto grid w-full max-w-105 gap-3">{STEPS.map((w, i) => <div key={i} className="flex items-center gap-2.5 rounded-md border bg-card px-3 py-3"><Skeleton className="size-4" /><Skeleton className={`h-3 ${w}`} /></div>)}</div>
      </div>
    </Loading>
  );
}
