import * as React from "react";

import { useTopics, type OperationSource } from "@/api/apis/operations";
import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { plural, sayCount } from "@/lib/values";
import { nameOf, type Ways } from "./OperationList";

const FIRST = 12;
const LINK = "rounded-sm font-medium text-link outline-none hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-2 focus-visible:outline-ring wrap-anywhere max-md:flex max-md:min-h-11 max-md:items-center";

/** What the service is about, while no operation is chosen: its topics, with the first operations of each. */
export function Topics({ source, onTopic, hrefOf, onOpen }: Ways & { source: OperationSource; /** Searches for the topic. */ onTopic: (topic: string) => void }) {
  const [all, setAll] = React.useState(false);
  const { data = [], isError, isPending, refetch } = useTopics(source, true);
  const named = data.filter((t) => t.name !== "");
  return (
    <div className="grid content-start gap-3">
      <div>
        <h2 className="text-base font-semibold">Choose an operation</h2>
        <p className="text-muted-foreground">Its parameters and responses are shown here.</p>
      </div>
      {isPending && <Loading label="Loading the topics"><LoadingRows rows={6} /></Loading>}
      {isError && <NotLoaded small what="The topics" still="You can still choose an operation from the list." onRetry={() => void refetch()} />}
      <div className="grid grid-cols-[repeat(auto-fill,minmax(15rem,1fr))] gap-3">
        {(all ? named : named.slice(0, FIRST)).map((t) => (
          <section key={t.name} className="rounded-lg border bg-card p-3.5">
            <h3><Button type="button" variant="link" wrap className="px-0 text-left no-underline hover:underline" onClick={() => onTopic(t.name)} title={`Show ${plural(t.count, "operation")}`}><span className="wrap-anywhere">{t.name}</span> <span className="font-normal text-muted-foreground">{sayCount(t.count)}</span></Button></h3>
            <ul className="grid gap-2 pt-1">
              {t.operations.map((o) => <li key={`${o.spec}|${o.id}`}><a className={LINK} href={hrefOf(o)} onClick={openHere(() => onOpen(o))}>{nameOf(o)}</a></li>)}
            </ul>
          </section>
        ))}
      </div>
      {named.length > FIRST && <div><Button type="button" variant="link" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${named.length} topics`}</Button></div>}
    </div>
  );
}
