import type { ConnectionProblem, OneConnection } from "@/api/admin/hooks/connectionList";
import { useHealth, type Health } from "@/api/appdb/health";
import { STATES } from "./words";

type Report = Pick<Health, "status" | "generated_at">;

const ORDER = Object.keys(STATES);
const isNewer = (report: Report, than?: string) => !than || Date.parse(report.generated_at) > Date.parse(than);

/** The connection as the newer of two checks has it: the one the server keeps, or what the Health part just read. */
export function withHealth(c: OneConnection, report?: Report): OneConnection {
  if (!report || !isNewer(report, c.database?.checked_at)) return c;
  const { status = "healthy", generated_at: since } = report;
  const others = c.problems.filter((p) => !["trouble", "unknown", "works"].includes(p.state));
  const found: ConnectionProblem[] = status === "healthy" ? [] : [{ state: "trouble", reason: status, since }];
  const problems = [...others, ...found].sort((a, b) => ORDER.indexOf(a.state) - ORDER.indexOf(b.state));
  return { ...c, database: { status, checked_at: since }, problems: problems.length ? problems : [{ state: "works" }], state: problems[0]?.state ?? "works" };
}

/** The title of the page never says another thing than its Health part. */
export function useWithHealth(c: OneConnection, part?: string): OneConnection {
  const isDatabase = c.kind === "appdb";
  const { data } = useHealth(c.name, isDatabase && part === "health");
  return withHealth(c, isDatabase ? data : undefined);
}
