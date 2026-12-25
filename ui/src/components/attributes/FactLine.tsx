import { cn } from "@/lib/utils";

/** One fact in a list of them: its name, its value, and what changes it. In a narrow place the value stands under the name: where `narrow` says so, and where the list around it (an `@container`) has no room for three columns. */
export function FactLine({ name, side, narrow, children }: { name: React.ReactNode; side?: React.ReactNode; narrow?: boolean; children: React.ReactNode }) {
  return (
    <div className={cn("grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-3 gap-y-0.5 py-2", !narrow && "@md:min-h-10 @md:grid-cols-[7.5rem_minmax(0,1fr)_auto]")}>
      <dt className={cn("text-muted-foreground wrap-anywhere", !narrow && "@md:pt-0.5")}>{name}</dt>
      <dd className={cn("col-start-1 min-w-0", !narrow && "@md:col-start-2 @md:pt-0.5")}>{children}</dd>
      {side && <dd className={cn("col-start-2 row-span-2 row-start-1", !narrow && "@md:col-start-3 @md:row-span-1")}>{side}</dd>}
    </div>
  );
}
