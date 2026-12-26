import { useState } from "react";
import { House, TriangleAlert } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Loading, Say } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";
import { useOwnHeading } from "@/lib/pageHeading";

/** What stands in for a page while its code is fetched, once: a toolbar over a list, which most pages are. */
export function PageLoading() {
  return (
    <Loading label="Loading page">
      <div className="grid gap-3">
        <div className="flex gap-2"><Skeleton className="h-8 w-72" /><Skeleton className="h-8 w-24" /></div>
        <div className="h-96 rounded-lg border bg-card" />
      </div>
    </Loading>
  );
}

/** The same for Settings: the list of sections, and the open one beside it, which says its own name. */
export function SettingsLoading() {
  useOwnHeading();
  return (
    <Loading label="Loading settings">
      <h1 className="sr-only">Settings</h1>
      <div className="grid gap-4 md:grid-cols-[13rem_minmax(0,1fr)] md:gap-6">
        <div className="grid content-start gap-3"><Skeleton className="h-8" /><div className="h-96 rounded-lg border bg-card max-md:hidden" /></div>
        <div className="grid content-start gap-3.5"><Skeleton className="h-6 w-40" /><Skeleton className="h-4 w-80 max-w-full" /><div className="h-72 rounded-lg border bg-card" /></div>
      </div>
    </Loading>
  );
}

/** What stands in for a page that did not arrive, or stopped working while it was drawn. */
export function PageFailed({ onHome }: { onHome: () => void }) {
  const [reloading, setReloading] = useState(false);
  const reload = () => {
    setReloading(true);
    window.location.reload();
  };
  return (
    <Say
      error
      icon={TriangleAlert}
      title="Something went wrong"
      actions={
        <>
          <Button onClick={reload} busy={reloading && "Reloading"}>Reload page</Button>
          <Button variant="outline" onClick={onHome}><House aria-hidden />Go to Home</Button>
        </>
      }
    >
      This page could not be displayed. If the problem continues, contact an administrator.
    </Say>
  );
}
