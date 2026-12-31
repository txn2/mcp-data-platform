import { ChartColumn, SearchX } from "lucide-react";

import type { Missing } from "@/api/portal/hooks/logReport";
import { Button } from "@/components/ui/button";
import { NotLoaded, Say } from "@/components/ui/say";
import { capital } from "../work/workWords";
import type { ReportLook } from "./reportAddress";

/** Each choice that can name something that is gone, and the report without it. */
const GONE: Record<Exclude<Missing, "log">, { what: string; without: Partial<ReportLook> }> = {
  show: { what: "The field it adds up", without: { show: undefined, currency: undefined } },
  rows: { what: "The field or attribute of its rows", without: { rows: undefined } },
  columns: { what: "The field or attribute of its columns", without: { columns: undefined } },
  project: { what: "The project it covers", without: { project: undefined } },
};
const NOT_THERE = "no longer exists, or you do not have access to it.";

export interface Refused {
  status?: number;
  message: string;
  body?: { missing?: Missing };
}

/**
 * A link and a saved report can name a logbook, a field or a project that this
 * reader does not have, or that is gone. What it is called is not said, since the
 * two are not told apart. The choices stay, so that another can be made.
 */
export function Failed({ error, saved, onAgain, onClear, onWithout }: { error: Refused; saved: boolean; onAgain: () => void; onClear: () => void; onWithout: (without: Partial<ReportLook>) => void }) {
  // The server says what is wrong with the choices, such as more rows than it answers.
  if (error.status === 400) return <Say error icon={ChartColumn} title="This report cannot be shown" actions={<Button type="button" onClick={() => onWithout({ rows: undefined, columns: undefined, currency: undefined })}>Show it by person</Button>}>{capital(error.message)}</Say>;
  if (![403, 404].includes(error.status ?? 0)) return <NotLoaded what="The report" onRetry={onAgain} />;
  const missing = error.body?.missing;
  if (missing && missing !== "log") {
    const { what, without } = GONE[missing];
    return <Say error icon={SearchX} title="This report is not available" actions={<Button type="button" onClick={() => onWithout(without)}>Show it without that</Button>}>{what} {NOT_THERE}</Say>;
  }
  return (
    <Say error icon={SearchX} title="This report is not available" actions={<Button type="button" onClick={onClear}>Start with another report</Button>}>
      {saved ? `The logbook of this report ${NOT_THERE} Choose another one, or start with another report.` : `A logbook, field or project in the link ${NOT_THERE}`}
    </Say>
  );
}
