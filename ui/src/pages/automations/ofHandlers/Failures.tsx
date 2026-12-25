import { useState, type ReactNode } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";

import type { HandlerFailure } from "@/api/admin/hooks/connectionHandlers";
import { useCallFailures, type OfHandler } from "@/api/automations/of";
import { Button } from "@/components/ui/button";
import { TextBox } from "@/components/ui/document-parts";
import { JsonBlock } from "@/components/ui/json";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { plural, sayDuration } from "@/lib/values";
import { Few } from "../parts/Few";

// What failed in the last 7 days: requests of an address (#3411), and calls on
// which the code of a policy or a transform broke (#3414). It is all text: the
// one who called may have written it.

const MOST_REQUESTS = 20;
const MOST_CALLS = 100;

function Folded({ title, children }: { title: string; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const Arrow = open ? ChevronDown : ChevronRight;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <div><Button type="button" variant="link" wrap className="px-0" aria-expanded={open} onClick={() => setOpen(!open)}><Arrow aria-hidden />{title}</Button></div>
      {open && children}
    </div>
  );
}

const sayMany = (n: number, most: number, one: string) => `${n >= most ? `The last ${plural(n, one)}` : plural(n, one)} in the last 7 days`;

export function FailedRequests({ handler: { failures = [] } }: { handler: OfHandler }) {
  if (failures.length === 0) return <p className="text-xs text-muted-foreground">No request failed in the last 7 days.</p>;
  return (
    <Folded title={sayMany(failures.length, MOST_REQUESTS, "failed request")}>
      <Few items={failures}>
        {(shown) => (
          <ul>
            {shown.map((f) => (
              <li key={f.id} className="border-t py-1.5">
                <span className="line-clamp-3 wrap-anywhere">{f.error.trim().split("\n").pop()}</span>
                <span className="block text-xs text-muted-foreground"><When at={f.created_at} />, {f.method}, status {f.status}, after {sayDuration(f.duration_ms)}</span>
              </li>
            ))}
          </ul>
        )}
      </Few>
      <p className="text-xs text-muted-foreground">The person who called does not see these messages. They are deleted after 7 days.</p>
    </Folded>
  );
}

function FailedCall({ failure: f, nameOf }: { failure: HandlerFailure; nameOf: (email: string) => string }) {
  const [open, setOpen] = useState(false);
  return (
    <li className="grid grid-cols-[minmax(0,1fr)] gap-1 border-t py-1.5">
      <span className="line-clamp-4 wrap-anywhere">{f.error}</span>
      <span className="text-xs text-muted-foreground"><When at={f.at} />, {nameOf(f.user)}</span>
      <div><Button type="button" variant="link" className="px-0" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide the call" : "Show the call"}</Button></div>
      {open && (
        <>
          <JsonBlock title="What the code got" value={f.call} />
          <p className="font-semibold">What it printed</p>
          {f.prints ? <TextBox label="What it printed">{f.prints}</TextBox> : <p className="text-muted-foreground">Nothing.</p>}
        </>
      )}
    </li>
  );
}

/** Only administrators can read these: they hold calls of other people. */
export function FailedCalls({ automation, handler: { handler }, nameOf }: { automation: string; handler: OfHandler; nameOf: (email: string) => string }) {
  const { data, isPending, refetch } = useCallFailures(automation, handler);
  if (isPending) return <Loading label="Loading the failures"><LoadingRows rows={1} /></Loading>;
  if (!data) return <NotLoaded small what="The failures" onRetry={() => void refetch()} />;
  if (data.length === 0) return <p className="text-xs text-muted-foreground">No failures in the last 7 days.</p>;
  return (
    <Folded title={sayMany(data.length, MOST_CALLS, "failure")}>
      <Few items={data}>{(shown) => <ul>{shown.map((f) => <FailedCall key={f.id} failure={f} nameOf={nameOf} />)}</ul>}</Few>
      <p className="text-xs text-muted-foreground">Only administrators can see these. They are deleted after 7 days.</p>
    </Folded>
  );
}
