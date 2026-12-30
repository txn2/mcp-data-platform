import type { LogReport } from "@/api/portal/hooks/logReport";
import type { Log } from "@/api/portal/hooks/logs";
import { useProjects } from "@/api/portal/hooks/projects";
import { ListField } from "@/components/ui/choice-field";
import { compareNames } from "@/lib/sortByName";
import { DATES, type Dates, type ReportLook } from "./reportAddress";

// A listbox has no empty value, so "none" and "all" stand for nothing chosen.
const NONE = "-";

interface Props {
  look: ReportLook;
  logs: Log[];
  log: string;
  /** What is shown now, with what else there is to choose. Undefined until it is read. */
  report?: LogReport;
  /** The page of one project has no choice of project. */
  anyProject: boolean;
  onLook: (next: Partial<ReportLook>) => void;
}

const options = (list: { key: string; label: string }[]) => list.map(({ key, label }) => ({ value: key, label }));
const FIELD = "min-w-0 max-md:min-w-[45%] max-md:flex-1 md:w-44";

/** The choices of a report: which log, what of it, by what, when and where. */
export function Pickers({ look, logs, log, report, anyProject, onLook }: Props) {
  // Another log has other fields, so what was chosen of the last one goes.
  const onLog = (key: string) => onLook({ log: key, show: undefined, rows: undefined, columns: undefined, currency: undefined });
  return (
    <>
      <ListField className={FIELD} label="Log" required value={log} options={options(logs)} onChange={onLog} />
      {report && <OfLog report={report} look={look} onLook={onLook} />}
      <ListField<Dates> className={FIELD} label="Dates" required value={look.dates} options={[...DATES]} onChange={(dates) => onLook({ dates })} />
      {anyProject && <Project value={look.project} onLook={onLook} />}
    </>
  );
}

function OfLog({ report: { show, rows, columns, choices, currency }, look, onLook }: { report: LogReport; look: ReportLook; onLook: Props["onLook"] }) {
  const { shows, dimensions, currencies = [] } = choices;
  const others = dimensions.filter((d) => d.key !== rows.key);
  // What was in the columns cannot be in both.
  const onRows = (key: string) => onLook({ rows: key, ...(key === columns?.key && { columns: undefined }) });
  return (
    <>
      <ListField className={FIELD} label="Show" required value={look.show ?? show} options={options(shows)} onChange={(key) => onLook({ show: key, currency: undefined })} />
      {currencies.length > 1 && <ListField className={FIELD} label="Currency" required value={currency ?? null} options={currencies.map((c) => ({ value: c, label: c }))} onChange={(c) => onLook({ currency: c })} />}
      <ListField className={FIELD} label="Rows" required value={look.rows ?? rows.key} options={options(dimensions)} onChange={onRows} />
      <ListField className={FIELD} label="Columns" required value={columns?.key ?? NONE} options={[{ value: NONE, label: "None" }, ...options(others)]} onChange={(key) => onLook({ columns: key === NONE ? undefined : key })} />
    </>
  );
}

function Project({ value, onLook }: { value?: string; onLook: Props["onLook"] }) {
  const all = useProjects("any").data?.projects ?? [];
  const named = [...all].sort((a, b) => compareNames(a.name, b.name)).map((p) => ({ value: p.id, label: p.parent ? `${p.name}, in ${p.parent}` : p.name }));
  // A link can name a project that this reader does not open. The report says so, and all of them is one press away.
  const lost = value && !named.some((p) => p.value === value) ? [{ value, label: "Another project" }] : [];
  return <ListField className={FIELD} label="Project" required value={value ?? NONE} options={[{ value: NONE, label: "All projects" }, ...lost, ...named]} onChange={(key) => onLook({ project: key === NONE ? undefined : key })} />;
}
