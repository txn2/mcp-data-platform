import type { OfHandler } from "@/api/automations/of";
import { FormFold } from "@/components/ui/form-fold";
import { Note } from "@/components/ui/say";
import { useAuthStore } from "@/stores/auth";
import type { One } from "../page/useOne";
import { LastEvent } from "./forms/LastEvent";

// What a webhook's source does to it: nothing arrives while it is off, and
// nothing new starts while too much waits (#3412).

const MOST_WAITING = 100;

function Standing({ handler: { source } }: { handler: OfHandler }) {
  if (!source) return null;
  const form = source.kind === "form";
  if (!source.enabled) return <Note tone="warn" title="The source is turned off.">{form ? "People cannot send the form" : "It takes no events"}, so nothing starts the automation.</Note>;
  if ((source.waiting ?? 0) < MOST_WAITING) return null;
  return <Note tone="warn" title={`${MOST_WAITING} events are waiting, which is the limit.`}>New events do not start the automation until some are done. They are kept in {form ? "the submissions" : "the source"}.</Note>;
}

/** The newest event is for administrators, and for the owner of the form that it came from. */
export function Source({ one, handler: h }: { one: One; handler: OfHandler }) {
  const admin = useAuthStore((s) => s.isAdmin());
  const form = h.source?.kind === "form";
  return (
    <>
      <Standing handler={h} />
      {admin || (form && one.can)
        ? <FormFold label="The last event" about="What the code gets"><LastEvent automation={one.id} source={h.event_source!} form={form} /></FormFold>
        : <p className="text-xs text-muted-foreground">Only an administrator can see the events of this source.</p>}
    </>
  );
}
