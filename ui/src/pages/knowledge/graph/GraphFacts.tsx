import { useCatalogTable, type CatalogTable } from "@/api/portal/hooks/catalogTables";
import { useNames } from "@/api/portal/hooks/names";
import { useReach, type WebNode } from "@/api/portal/hooks/knowledgeWeb";
import { Button } from "@/components/ui/button";
import { markdownToPlainText } from "@/lib/markdownText";
import { plural, sayCount } from "@/lib/values";
import { short } from "../insights/words";
import { namesIn } from "../tables/words";

const LINE = 160;

function Described({ table }: { table: CatalogTable }) {
  const text = short(markdownToPlainText(table.aspects.description ?? ""), LINE);
  const all = (table.aspects.owners ?? []).map((o) => o.owner);
  const owners = all.map(namesIn(table, useNames(all))).join(", ");
  return (
    <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 wrap-anywhere [&_dt]:text-muted-foreground">
      <dt>What it is</dt><dd>{text || <span className="text-muted-foreground">No description yet</span>}</dd>
      <dt>Owner</dt><dd>{owners || <span className="text-muted-foreground">Nobody yet</span>}</dd>
    </dl>
  );
}

/** What the catalog says about a table. */
function TableFacts({ reference }: { reference: string }) {
  const { data, error, isFetching, refetch } = useCatalogTable(reference);
  if (data) return <Described table={data} />;
  if (!error || isFetching) return <p role="status" className="text-muted-foreground">Loading the catalog description…</p>;
  if ((error as { status?: number }).status === 404) return <p className="text-muted-foreground">The catalog does not know this table. A page names it, so check whether the name is right.</p>;
  return <p>The catalog description could not be loaded. <Button type="button" variant="link" className="px-0" onClick={() => void refetch()}>Try again</Button></p>;
}

/** What is known about the chosen item, beside what it is linked with. */
export function GraphFacts({ node, writes }: { node: WebNode; writes: boolean }) {
  const own = () => {
    if (node.state === "deleted") return <p>It appears here because another item still links to it. {writes ? "Remove or replace that link." : "Anyone who can edit the page can remove the link."}</p>;
    return node.kind === "dataset" ? <TableFacts reference={node.ref} /> : null;
  };
  return (
    <>
      {own()}
      {node.hidden > 0 && <p className="text-muted-foreground">{plural(node.hidden, "more item is", "more items are")} connected with it. You do not have access to {node.hidden === 1 ? "it, so it is not" : "them, so they are not"} listed.</p>}
    </>
  );
}

/** How much hangs on it, counted by the server over everything and not only over what is drawn. */
export function Reaches({ reference }: { reference: string }) {
  const { data } = useReach(reference);
  if (!data || data.before + data.after === 0) return null;
  return <p className="text-xs text-muted-foreground">Through any number of steps: {data.more && "at least "}{sayCount(data.before)} before it, {sayCount(data.after)} after it.</p>;
}
