import { useId } from "react";
import { Info, X } from "lucide-react";
import type { Resource } from "@/api/resources/types";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { DetailRow } from "@/components/viewer/DetailRow";
import { INCOMPLETE, hasSiteTimes, siteState, siteTime, sitesSentence, timesProblem, type TimesDraft } from "./siteTimesFormat";

/** SiteStateBadge is what sites do with a file now; nothing for one always shown. */
export function SiteStateBadge({ resource, className }: { resource: Resource; className?: string }) {
  const state = siteState(resource);
  if (!state) return null;
  return (
    <Badge variant={state.variant} className={className}>
      {state.label}
    </Badge>
  );
}

/** SiteTimesRows are a file's times in its Details (#3253). */
export function SiteTimesRows({ resource: r }: { resource: Resource }) {
  if (!hasSiteTimes(r)) return null;
  const state = siteState(r);
  return (
    <>
      <DetailRow label="On sites">{state ? <SiteStateBadge resource={r} /> : "Always shown"}</DetailRow>
      {r.visible_from && state?.kind !== "waiting" && <DetailRow label="Shown from">{siteTime(r.visible_from)}</DetailRow>}
      {r.visible_until && <DetailRow label="Until">{siteTime(r.visible_until)}</DetailRow>}
    </>
  );
}

/** NotOnSitesYet says who sees a file that waits for its time. */
export function NotOnSitesYet({ resource: r }: { resource: Resource }) {
  if (!r.visible_from || siteState(r)?.kind !== "waiting") return null;
  return (
    <Alert data-testid="not-on-sites-yet">
      <Info />
      <AlertTitle>Not on any site yet</AlertTitle>
      <AlertDescription>
        Nobody can see this file&apos;s page, title or address on a site before {siteTime(r.visible_from)}. People who can open the folder see it here.
      </AlertDescription>
    </Alert>
  );
}

function TimeField({ id, label, none, value, problem, onChange }: { id: string; label: string; none: string; value: string; problem?: string; onChange: (v: string) => void }) {
  return (
    <div className="space-y-1">
      <div className="flex h-6 items-center justify-between">
        <Label htmlFor={id} className="text-xs text-muted-foreground">
          {label}
        </Label>
        {value !== "" && (
          <Button type="button" variant="ghost" size="sm" className="h-6 px-1.5 text-xs" aria-label={`Clear ${label}`} onClick={() => onChange("")}>
            <X />
            Clear
          </Button>
        )}
      </div>
      <Input
        id={id}
        type="datetime-local"
        // Emptied by hand, a field with part of a date left in it reads as "".
        value={value === INCOMPLETE ? "" : value}
        onChange={(e) => onChange(e.target.validity.badInput ? INCOMPLETE : e.target.value)}
        aria-invalid={problem ? true : undefined}
        aria-describedby={`${id}-note`}
      />
      <p id={`${id}-note`} className={`min-h-4 text-xs ${problem ? "text-destructive" : "text-muted-foreground"}`}>
        {problem || (value === "" && none)}
      </p>
    </div>
  );
}

/** SiteTimesFields is the On sites section of a file's edit dialog (#3253), for someone who may change the file and one a site makes a page from. */
export function SiteTimesFields({ resource, canModify, value, onChange }: { resource: Resource; canModify: boolean; value: TimesDraft; onChange: (v: TimesDraft) => void }) {
  const id = useId();
  if (!canModify || !hasSiteTimes(resource)) return null;
  const problem = timesProblem(value);
  const about = resource.on_sites ? sitesSentence(resource.on_sites) : "No site makes a page from this file now.";
  return (
    <fieldset className="space-y-2 border-t pt-4">
      <legend className="float-left mb-2 w-full text-sm font-medium">On sites</legend>
      <p className="clear-both text-xs text-muted-foreground">{about} Set times to show the page only between them.</p>
      <div className="grid gap-x-3 gap-y-1 sm:grid-cols-2">
        <TimeField id={`${id}-from`} label="Show from" none="Now" value={value.from} problem={problem.from} onChange={(from) => onChange({ ...value, from })} />
        <TimeField id={`${id}-until`} label="Show until" none="No end" value={value.until} problem={problem.until} onChange={(until) => onChange({ ...value, until })} />
      </div>
      <p className="text-xs text-muted-foreground">
        Times are in {Intl.DateTimeFormat().resolvedOptions().timeZone}. The site changes within a minute of each.
      </p>
    </fieldset>
  );
}
