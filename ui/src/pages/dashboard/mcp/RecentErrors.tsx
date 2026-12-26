import { useEvent, useEvents, type EventRow } from "@/api/admin/hooks/events";
import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { formatUser } from "@/lib/formatUser";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { sayMomentInFull, sayWhen } from "@/lib/values";
import { CALLS, callsPath, mid } from "../address";
import { EventSheet } from "../events/EventSheet";
import { Part } from "../Numbers";

const NEWEST = 5;

function Row({ event: e, who, href, onOpen }: { event: EventRow; who: string; href: string; onOpen: () => void }) {
  return (
    <li className="border-t first:border-t-0">
      <a href={href} onClick={openHere(onOpen)} className="grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-4 rounded-md px-1 py-2 outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring max-md:min-h-13">
        <span className="min-w-0">
          <span className="line-clamp-2 wrap-anywhere"><span className="font-medium text-link">{e.title}</span>{e.connection && <span className="text-muted-foreground"> {e.connection}</span>}</span>
          <span className="line-clamp-2 wrap-anywhere">{e.reason_name ?? "No error message was recorded."}</span>
          {e.error && <span className="line-clamp-2 text-xs text-muted-foreground wrap-anywhere">{e.error}</span>}
        </span>
        <span className="max-w-40 text-right text-xs text-muted-foreground"><span className="block truncate">{who}</span><time dateTime={e.at} title={sayMomentInFull(new Date(e.at))}>{sayWhen(new Date(e.at))}</time></span>
      </a>
    </li>
  );
}

/** The newest failed calls. Each opens here, and closing it leads back to its row. */
export function RecentErrors({ at, period, currentPath, onNavigate }: { at: string; period: string; currentPath: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  const state: ListState = { ...EMPTY_LIST, filters: { at: [at], st: ["failed"], event: CALLS } };
  const [, , open] = useListAddress(currentPath, onNavigate);
  const list = useEvents(state, { perPage: NEWEST, grows: false });
  const one = useEvent({ state, open, list });
  const who = (person: string) => (person.includes("@") ? list.nameOf(person) : formatUser(person));
  return (
    <Part title="Recent Errors" sub={`Latest failed calls, ${mid(period)}`} loading={list.load === "loading"} failed={list.load === "failed"} onRetry={list.onAgain}>
      {list.rows.length === 0 ? <p className="text-muted-foreground">No failed calls in this period.</p> : (
        <>
          <ul>{list.rows.map((e) => <Row key={e.id} event={e} who={who(e.person)} href={open.href(e.id)} onOpen={() => open.onOpen(e.id)} />)}</ul>
          <Button type="button" variant="link" className="justify-self-start px-0" onClick={() => onNavigate(callsPath(at, { st: "failed" }))}>View all failed calls</Button>
        </>
      )}
      {open.id && <EventSheet {...one} onNavigate={onNavigate} />}
    </Part>
  );
}
