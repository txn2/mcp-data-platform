import { Fragment, useMemo } from "react";

import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { plural } from "@/lib/values";
import { Head, ItemRow } from "./GraphRows";
import { linkWords } from "./kinds";
import { networkSource } from "./itemSource";
import type { Connection } from "./network";
import type { Graph } from "./useGraph";

/** Two items, and how they are linked. */
export function ConnectForm({ graph: { net, view: { connect, from, to }, act } }: { graph: Graph }) {
  const start = useMemo(() => networkSource(net, to), [net, to]);
  const end = useMemo(() => networkSource(net, from), [net, from]);
  return (
    <>
      <Head title="Find a connection" onClose={act.close} />
      <p className="mt-1 text-muted-foreground">Select two items to see how they are linked.</p>
      <div className="mt-3 grid gap-3">
        <PickOneField required label="From" source={start} value={from || null} onChange={(ref) => act.connect(ref ?? "", to)} />
        <PickOneField required label="To" source={end} value={to || null} onChange={(ref) => act.connect(from, ref ?? "")} />
      </div>
      {!connect && from && to && <p role="status" className="mt-3">These items are not linked directly or through other items.</p>}
    </>
  );
}

/** The items of a connection, with what each link between them says. */
export function ConnectionPanel({ graph, connection: { items, links } }: { graph: Graph; connection: Connection }) {
  const { net, view: { from, to }, act } = graph;
  const say = (link: number, item: number) => linkWords(net.links[link]!.how).map(({ say: words }) => words[net.pairs[link]![0] === item ? 0 : 1]).join(" and ");
  return (
    <>
      <Head title="Connection found" onClose={act.close} />
      <p className="mt-1 mb-1.5 text-muted-foreground">{links.length === 1 ? "These two items are linked directly." : `The shortest connection between them, in ${plural(links.length, "step")}.`}</p>
      {items.map((item, n) => (
        <Fragment key={item}>
          <ItemRow graph={graph} item={item} />
          {n < links.length && <p className="py-0.5 pl-5.5 text-muted-foreground">{say(links[n]!, item)}</p>}
        </Fragment>
      ))}
      <Button type="button" variant="outline" className="mt-3" onClick={() => act.go({ connect: true, from, to }, true)}>Select other items</Button>
    </>
  );
}
