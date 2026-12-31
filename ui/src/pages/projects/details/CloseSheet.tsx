import { useState } from "react";

import { useCloseLog, useClosing, type ProjectLog } from "@/api/portal/hooks/logs";
import { refusalText } from "@/components/attributes/attributeFormat";
import { Button } from "@/components/ui/button";
import { DateField } from "@/components/ui/date-field";
import { Loading, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { dayName, sayClosedDays } from "../logs/closedWords";
import { capital, isoDay, today } from "../work/workWords";

/** The last day of the month before this one. */
const lastMonth = (now = new Date()) => isoDay(new Date(now.getFullYear(), now.getMonth(), 0));

/** What it is by now. What a project above this one closed stays closed here. */
function sayNow({ log, label }: ProjectLog, logs: ProjectLog[]): string {
  const left = logs.find((l) => l.log === log)?.closed;
  return left ? `${label} is closed up to ${dayName(left.up_to)}` : `${label} is open again`;
}

const sayRefused = (e: Error | null) => (e ? capital(refusalText(e, "Try again.")) : undefined);

/** Closes a logbook on a project up to a day, or opens it again (#3737). */
export function CloseSheet({ of, project, onClose }: { of: ProjectLog; project: string; onClose: () => void }) {
  const { log, label, closed } = of;
  const [day, setDay] = useState(closed?.up_to ?? lastMonth());
  const held = useClosing(project, log, day);
  const send = useCloseLog(project);
  const saved = { onSuccess: ({ logs }: { logs: ProjectLog[] }) => { toast({ text: sayNow(of, logs) }); onClose(); } };
  const close = () => send.mutate({ log, up_to: day, expected: held.data?.entries }, saved);
  const open = () => send.mutate({ log }, saved);
  const same = day === closed?.up_to;
  return (
    <Sheet
      open
      onClose={onClose}
      title={`Close days of ${label}`}
      dirty={!same && closed !== undefined}
      busy={send.isPending}
      onSubmit={close}
      failure={sayRefused(send.error)}
      footer={<>
        {closed && <Button type="button" variant="outline" className="mr-auto" disabled={send.isPending} onClick={open}>Open all days</Button>}
        <Button type="button" variant="outline" onClick={onClose}>Cancel</Button>
        <Button type="submit" busy={send.isPending && "Closing…"} disabled={!held.data || held.isPlaceholderData || same}>Close days</Button>
      </>}
    >
      {closed && <p>{sayClosedDays(closed)}.</p>}
      <DateField label="Close up to" required value={day} onChange={setDay} help="That day is closed as well." check={(v) => (v > today() ? "Select today or an earlier day." : "")} />
      <Covered of={held} day={day} />
      <p>Nobody can add, change or delete an entry of a closed day. Assistants and automations cannot do it either. A Lead can open the days again.</p>
    </Sheet>
  );
}

/** What a close up to that day covers. */
function Covered({ of: { data, isError, isLoading, isPlaceholderData, refetch }, day }: { of: ReturnType<typeof useClosing>; day: string }) {
  return (
    <>
      {isError && <NotLoaded small what="The entries up to that day" onRetry={() => void refetch()} />}
      {isLoading && <Loading label="Counting the entries" />}
      {data && (
        <div className="rounded-md border px-3.5 py-3" aria-busy={isPlaceholderData}>
          <p className="font-semibold">{plural(data.entries, "entry", "entries")} up to {dayName(day)}{data.totals.map((t) => `, ${t.text}`).join("")}</p>
          <p className="text-muted-foreground">In this project, its epics, its work items and its sub-projects.{data.more && " There are more in sub-projects that you cannot open."}</p>
        </div>
      )}
    </>
  );
}
