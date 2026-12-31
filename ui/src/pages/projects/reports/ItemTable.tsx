import { useNames } from "@/api/portal/hooks/names";
import type { WorkItem } from "@/api/portal/hooks/work";
import { openHere } from "@/components/ui/list-name";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import { StateMark } from "../work/StateMark";
import { capital, sayDue } from "../work/workWords";
import { toWork, type Navigate } from "../words";

/** The work items behind a figure of a report (#3739). */
export function ItemTable({ items, onNavigate }: { items: WorkItem[]; onNavigate: Navigate }) {
  const names = useNames(items.map((x) => x.assignee));
  const who = (email?: string) => (email ? names[email.toLowerCase()] ?? email : "Unassigned");
  return (
    <Table data-grid>
      <TableHeader><TableRow><TableHead>Work item</TableHead><TableHead className="max-md:hidden">State</TableHead><TableHead className="max-md:hidden">Assignee</TableHead><TableHead className="text-right">Due</TableHead></TableRow></TableHeader>
      <TableBody>
        {items.map((x) => {
          const to = toWork(x.project, x.reference);
          return (
            <TableRow key={x.id} className="cursor-pointer" onClick={() => onNavigate(to)}>
              <TableCell className="min-w-44 whitespace-normal">
                <a href={inBase(to)} className="font-medium wrap-anywhere hover:text-link hover:underline" onClick={openHere(() => onNavigate(to))}>{x.title}</a>
                <span className="block text-xs text-muted-foreground">{x.reference} · {x.project_name}</span>
              </TableCell>
              <TableCell className="max-md:hidden"><StateMark state={x.state} /></TableCell>
              <TableCell className="max-md:hidden">{who(x.assignee)}</TableCell>
              <TableCell className={cn("text-right", x.late && "font-medium text-destructive")}>{capital(sayDue(x)) || "–"}</TableCell>
            </TableRow>
          );
        })}
      </TableBody>
    </Table>
  );
}
