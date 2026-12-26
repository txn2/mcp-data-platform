import { useState } from "react";

import { useRecentCalls, type RecentCall } from "@/api/portal/hooks/approvals";
import type { RequestPage } from "@/api/portal/hooks/requests";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { DocumentCard } from "@/components/ui/document-parts";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { plural, sayCount } from "@/lib/values";

export function CallSubject({ page: { request } }: { page: RequestPage }) {
  const text = request.rendering || (request.arguments ? JSON.stringify(request.arguments, null, 2) : "");
  return text ? <CodeBlock title="Blocked call" text={text} /> : null;
}

const OUTCOME: Record<RecentCall["outcome"], string> = { ran: "Completed", ran_on_allowance: "Completed with an earlier approval", held: "Blocked", refused: "Blocked", failed: "Failed" };
const FEW = 6;

/** The same person's calls like it, which say whether this one is unusual. */
export function Similar({ page }: { page: RequestPage }) {
  const waits = page.status === "pending";
  const name = useName(page.requested_by) ?? page.requested_by;
  return waits ? <DocumentCard title={`Similar calls by ${name} in the last 24 hours`}><Calls id={page.id} /></DocumentCard> : null;
}

function Calls({ id }: { id: string }) {
  const { data, isError, isFetching, refetch } = useRecentCalls(id, true);
  const [all, setAll] = useState(false);
  if (!data) return isError ? <NotLoaded small what="Similar calls" onRetry={isFetching ? undefined : () => void refetch()} /> : <Loading label="Loading similar calls"><LoadingRows rows={3} /></Loading>;
  if (data.length === 0) return <p className="text-muted-foreground">None.</p>;
  return (
    <>
      <ul>{(all ? data : data.slice(0, FEW)).map((c, i) => <Recent key={i} call={c} />)}</ul>
      {data.length > FEW && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(data.length)}`}</Button>}
    </>
  );
}

const Recent = ({ call }: { call: RecentCall }) => (
  <li className="flex flex-wrap items-center gap-x-4 border-b py-2 last:border-b-0">
    <span className="flex-1"><When at={call.at} /></span>
    <span>{call.items > 0 ? plural(call.items, "item") : "Size not recorded"}</span>
    <span className="min-w-45 text-right text-muted-foreground max-md:min-w-0">{OUTCOME[call.outcome]}</span>
  </li>
);
