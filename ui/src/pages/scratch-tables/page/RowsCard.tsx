import { useFirstRows, type FirstRows, type ScratchDetail } from "@/api/tables/scratch";
import { SectionCard } from "@/components/patterns/SectionCard";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { Scrolls } from "@/components/ui/scrolls";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { plural, sayCount } from "@/lib/values";

const SHOWN = 12;
const REFUSED = 403;

/** The first rows, so that a person sees whether the file was read as they meant. */
export function RowsCard({ table: t }: { table: ScratchDetail }) {
  const { data, error, isPending, refetch } = useFirstRows(t, t.state !== "file_gone");
  if (t.state === "file_gone") return null;
  return (
    <SectionCard title="First rows">
      {isPending && <LoadingRows rows={4} />}
      {error && <Failed error={error} onRetry={() => void refetch()} />}
      {data && <Rows data={data} />}
    </SectionCard>
  );
}

const Failed = ({ error, onRetry }: { error: Error; onRetry: () => void }) =>
  (error as { status?: number }).status === REFUSED ? <p className="text-muted-foreground">{error.message}</p> : <NotLoaded small what="The first rows" onRetry={onRetry} />;

function Rows({ data: { columns, rows, total } }: { data: FirstRows }) {
  if (rows.length === 0) return <p className="text-muted-foreground">The table has no rows yet.</p>;
  const shown = columns.slice(0, SHOWN);
  const many = columns.length > SHOWN ? `, ${SHOWN} of ${sayCount(columns.length)} columns` : "";
  return (
    <div className="grid gap-2">
      <Scrolls label="First rows of the table" className="rounded-md border">
        <Table data-grid>
          <TableHeader><TableRow>{shown.map((c, i) => <TableHead key={i} scope="col">{c.name}</TableHead>)}</TableRow></TableHeader>
          <TableBody>
            {rows.map((row, r) => (
              <TableRow key={r}>{shown.map((_, i) => <TableCell key={i}><Value text={row[i] ?? null} /></TableCell>)}</TableRow>
            ))}
          </TableBody>
        </Table>
      </Scrolls>
      <p className="text-muted-foreground">{total === undefined ? plural(rows.length, "row") : `${sayCount(rows.length)} of ${plural(total, "row")}`}{many}</p>
    </div>
  );
}

const Value = ({ text }: { text: string | null }) =>
  text === null || text === "" ? <span className="text-muted-foreground">empty</span> : <span className="block max-w-72 truncate" title={text}>{text}</span>;
