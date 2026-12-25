import { ListTree } from "lucide-react";

import { useSessionSteps, type SessionPage, type SessionStep } from "@/api/portal/hooks/sessions";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { Status } from "@/components/ui/status";
import { useListAddress } from "@/lib/useListAddress";
import { sayDate, sayDateAndHour, sayDuration, sayHour, sayMomentInFull } from "@/lib/values";
import { only } from "../../activity/only";
import { StepDrawer } from "./StepDrawer";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/** What was done, in order (#3312). One step opens beside the others. */
export function StepsList({ all, session, currentPath, onNavigate }: { all: boolean; session: SessionPage; currentPath: string; onNavigate: Navigate }) {
  const [state, onState, open] = useListAddress(currentPath, onNavigate);
  const { list, steps } = useSessionSteps({ all, id: session.id, state, open, running: session.running });
  const time = clockOf(session);
  return (
    <>
      <ListPage
        {...list}
        fresh={undefined}
        within
        title="Steps"
        nouns={["step", "steps"]}
        icon={ListTree}
        state={state}
        onState={onState}
        startSort={{ key: "at", dir: "asc" }}
        open={open.id}
        nameLabel="Why, and what was done"
        nameSorts={false}
        ranked={false}
        columns={columnsOf(time)}
        rowOf={(s) => ({ ...rowOf(s, time.clock), href: open.href(s.id), onOpen: () => open.onOpen(s.id) })}
        filters={[{ id: "failed", label: "Only failed", kind: "only", options: only(list.choices("failed"), "yes") }]}
        searchLabel="Find a step"
        empty="Nothing was recorded in this session."
      />
      {open.id && <StepDrawer all={all} id={open.id} step={list.rows.find((s) => s.id === open.id)} steps={steps} onClose={open.onClose} onNavigate={onNavigate} />}
    </>
  );
}

const wordOf = ({ failed, held }: SessionStep) => (held ? "Waiting for approval" : failed ? "Failed" : "Done");
const took = (s: SessionStep) => (s.held ? "Nothing ran yet" : sayDuration(s.duration_ms));

type Clock = (s: SessionStep) => string;

/** The hour is enough, unless the session went on for more than a day. */
function clockOf({ started_at, last_active_at }: SessionPage): { clock: Clock; width: number } {
  const oneDay = sayDate(new Date(started_at)) === sayDate(new Date(last_active_at));
  return { clock: (s) => (oneDay ? sayHour : sayDateAndHour)(new Date(s.at)), width: oneDay ? 92 : 150 };
}

const columnsOf = ({ clock, width }: ReturnType<typeof clockOf>): ListColumn<SessionStep & { id: string }>[] => [
  { id: "result", label: "Result", text: wordOf, cell: (s) => <Status word={wordOf(s)} />, width: 110 },
  { id: "at", label: "Time", text: clock, cell: (s) => <time dateTime={s.at} title={sayMomentInFull(new Date(s.at))}>{clock(s)}</time>, width, order: "time" },
  { id: "took", label: "Took", text: took, width: 100 },
];

/** Why it was done, then with what. A failed one says why it failed. */
function rowOf(s: SessionStep, clock: Clock): Pick<ListRow, "id" | "name" | "under" | "line"> {
  const did = [s.tool_title, s.connection].filter(Boolean).join(", ");
  const written = s.line ? `Line ${s.line} of the code` : "";
  const says = s.error && !s.held ? s.error.split("\n")[0]! : "";
  const what = s.purpose ? did : written;
  const under = [what, says].filter(Boolean).join(": ");
  return {
    id: s.event_id,
    name: s.purpose || did,
    under: under || undefined,
    line: [<Status key="result" word={wordOf(s)} />, clock(s), took(s), what, says && <span key="why" className="text-destructive">{says}</span>].filter(Boolean),
  };
}
