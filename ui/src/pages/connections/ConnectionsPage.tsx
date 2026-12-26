import { useState } from "react";
import { Cable, Plug, Plus } from "lucide-react";

import { useConnections, useTestConnection, useTestConnections, type ListedConnection } from "@/api/admin/hooks/connectionList";
import type { BulkResult } from "@/api/changes";
import { AttributeChips } from "@/components/attributes/AttributeChips";
import { AttributeFilter } from "@/components/attributes/AttributeFilter";
import { byAttributes } from "@/components/attributes/termList";
import { withAttributeParam } from "@/components/attributes/attributeTerms";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { ListPage } from "@/components/ui/list";
import { Note } from "@/components/ui/say";
import { toast } from "@/lib/toast";
import { useListAddress } from "@/lib/useListAddress";
import { plural } from "@/lib/values";
import { columnsOf, filtersOf, rowOf, type RowDoing } from "./connectionRows";
import { DeleteConnection } from "./DeleteConnection";
import { sayTest } from "./sayTest";
import { PAGE } from "./words";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;

function sayBulkTest({ applied, skipped }: BulkResult): string {
  const worked = applied.length ? `${plural(applied.length, "connection")} answered.` : "";
  if (skipped.length === 0) return worked;
  const reasons = [...new Set(skipped.map((s) => s.reason))];
  return `${worked} ${worked ? skipped.length : plural(skipped.length, "connection")} did not${reasons.length === 1 ? `: ${reasons[0]}` : ". The reasons are in the list"}.`.trim();
}

/** Tries one connection, or several, and says how it ended. */
function useTests() {
  const [testing, setTesting] = useState<ReadonlySet<string>>(new Set());
  const one = useTestConnection();
  const several = useTestConnections();
  const running = (ids: string[], on: boolean) => setTesting((was) => new Set(on ? [...was, ...ids] : [...was].filter((id) => !ids.includes(id))));
  const failed = (e: Error) => toast({ text: `Nothing was tested: ${e.message}` });
  return {
    testing,
    several: several.isPending,
    test: (c: ListedConnection) => {
      running([c.id], true);
      one.mutate(c, { onSuccess: (answer) => toast({ text: sayTest(c.name, answer) }), onError: failed, onSettled: () => running([c.id], false) });
    },
    testAll: (ids: string[]) => {
      running(ids, true);
      several.mutate(ids, { onSuccess: (result) => toast({ text: sayBulkTest(result) }), onError: failed, onSettled: () => running(ids, false) });
    },
  };
}

function Notes({ noDatabase, unknown, onAgain }: { noDatabase: boolean; unknown: boolean; onAgain: () => void }) {
  return (
    <>
      {noDatabase && <Note title="This portal has no database.">Its connections are set in the configuration file of the server. Add, change and remove them there.</Note>}
      {unknown && <Note tone="warn" title="The state of the sign-ins could not be loaded.">A connection may need a new sign-in that this list does not show. <Button type="button" variant="link" className="px-1" onClick={onAgain}>Try again</Button></Note>}
    </>
  );
}

function Attention({ all, bad, only, onShow }: { all: number; bad: number; only: boolean; onShow: (which: "all" | "bad") => void }) {
  return (
    <SegmentedControl
      label="Show"
      value={only ? "bad" : "all"}
      onChange={onShow}
      options={[{ value: "all", label: "All connections", text: `All ${all}` }, { value: "bad", label: "Only those somebody has to act on", text: `Need attention ${bad}` }]}
    />
  );
}

/** What the list can offer: without a database nothing can be added or changed here, and nothing has attributes. */
function useOffers(list: ReturnType<typeof useConnections>, currentPath: string, onNavigate: Navigate) {
  const [route = "", search = ""] = currentPath.split(/\?|#/);
  const terms = attributesOf(currentPath);
  const setTerms = (next: string[]) => onNavigate(route + withAttributeParam(search, next), { replace: true });
  const facts = list.query.data;
  const noDatabase = facts?.has_database === false;
  return {
    noDatabase,
    bad: facts?.need_attention ?? 0,
    action: noDatabase ? undefined : <Button type="button" onClick={() => onNavigate(`${PAGE}/new`)}><Plus aria-hidden />Add a connection</Button>,
    tools: noDatabase ? undefined : <AttributeFilter kind="connection" terms={terms} onChange={setTerms} total={list.total} />,
    notes: (
      <>
        <Notes noDatabase={noDatabase} unknown={facts?.sign_ins_known === false} onAgain={list.onAgain} />
        <AttributeChips kind="connection" terms={terms} onChange={setTerms} />
      </>
    ),
    narrowedBy: byAttributes(terms, setTerms),
    empty: emptySays(noDatabase),
  };
}

const attributesOf = (path: string) => new URLSearchParams(path.split(/\?|#/)[1] ?? "").getAll("attr");

/** The databases, files, APIs and servers the portal is connected to, the ones with a problem first (#3461). */
export function ConnectionsPage({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useConnections(state, attributesOf(currentPath));
  const { noDatabase, bad, ...offers } = useOffers(list, currentPath, onNavigate);
  const { testing, several, test, testAll } = useTests();
  const [ids, setIds] = useState<Set<string>>(new Set());
  const [deleting, setDeleting] = useState<ListedConnection | null>(null);
  const show = (which: "all" | "bad") => onState({ ...state, page: 1, filters: { ...state.filters, attention: which === "bad" ? ["yes"] : [] } });
  const doing: RowDoing = { testing, test, remove: setDeleting, go: onNavigate };

  return (
    <>
      <ListPage
        {...list}
        {...offers}
        title="Connections"
        nouns={["connection", "connections"]}
        icon={Cable}
        intro="A connection links this portal to a database, files, an API or another server."
        state={state}
        onState={onState}
        startSort={{ key: "state", dir: "asc" }}
        columns={columnsOf(testing, list.nameOf, noDatabase)}
        rowOf={(c) => rowOf(c, doing)}
        wraps
        parts={list.all ? <Attention all={list.all} bad={bad} only={(state.filters.attention ?? []).includes("yes")} onShow={show} /> : undefined}
        filters={filtersOf(list, noDatabase)}
        searchLabel="Search connections"
        selection={{ ids, onChange: setIds, running: several ? "Testing…" : undefined, max: 500, actions: [[{ id: "test", label: "Test", icon: Plug, onSelect: () => testAll([...ids]) }]] }}
      />
      {deleting && <DeleteConnection connection={deleting} onClose={() => setDeleting(null)} />}
    </>
  );
}

function emptySays(noDatabase: boolean): string {
  if (noDatabase) return "This portal has no database, so its connections are set in the configuration file of the server. Add the first one there.";
  return "Connect a database, an API or another server. Assistants, automations and people can then use what it holds, as far as their persona allows.";
}
