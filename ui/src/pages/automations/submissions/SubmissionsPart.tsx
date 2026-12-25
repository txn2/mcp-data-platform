import { useState } from "react";
import { ClipboardList, Download, Lock, RefreshCw } from "lucide-react";

import { listQuery } from "@/api/list";
import { useHandlersOf } from "@/api/automations/of";
import { useFormFacts, useSubmissions, type FormFacts, type Question, type Submission } from "@/api/automations/submissions";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { Loading, NotLoaded, Note, Say } from "@/components/ui/say";
import { ItemLink } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayDateAndHour, sayHour } from "@/lib/values";
import type { One } from "../page/useOne";
import { Quiet } from "../parts/cells";
import { usePeople } from "../parts/useYou";
import { linkTo } from "../routes";
import { whyNot } from "../words";
import { inList, questionOf } from "./answers";
import { ExportSheet } from "./ExportSheet";
import { OneSubmission } from "./OneSubmission";

const FIRST = 6;
const CUT = 160;
const cut = (text: string) => (text.length > CUT ? `${text.slice(0, CUT - 1)}…` : text);
const NONE = 404;

/** The first column says it already. This one is what the list is sorted by. */
const RECEIVED: ListColumn<Submission> = { id: "received", label: "Received", text: (s) => sayDateAndHour(new Date(s.received_at)), width: 150, order: "time", hidden: true };

function columnOf(q: Question, i: number): ListColumn<Submission> {
  return {
    id: `answer-${q.name}`,
    label: cut(questionOf(q)),
    text: (s) => cut(inList(s, q).text),
    cell: (s) => {
      const { text, none } = inList(s, q);
      if (!none) return <span className="line-clamp-2 whitespace-normal wrap-anywhere">{cut(text)}</span>;
      return <Quiet>{text === "Encrypted" && <Lock aria-hidden className="mr-1 inline size-3.5" />}{text}</Quiet>;
    },
    width: 160,
    // The first questions of the form as it is now. The others wait to be chosen.
    hidden: i >= FIRST || !q.now || q.encrypted,
  };
}

/** How long they are kept, and where. */
function Kept({ facts, go }: { facts: FormFacts; go: One["go"] }) {
  const connection = facts.connection && `/connections/${encodeURIComponent(facts.connection)}`;
  return (
    <p className="text-xs text-muted-foreground wrap-anywhere">
      {facts.kept_days ? `Each submission is deleted after ${plural(facts.kept_days, "day")}.` : "Submissions are never deleted."} An administrator can change this.
      {facts.questions.some((q) => q.type === "file") && " Uploaded files stay in Resources."}
      {facts.table && connection && <> The submissions are in the table {facts.table} on the connection <ItemLink name={facts.connection!} href={linkTo(connection)} onOpen={() => go(connection)} />.</>}
    </p>
  );
}

/** Nobody sent anything: how people get to the form. */
function Nobody({ one }: { one: One }) {
  const url = useHandlersOf(one.id).data?.handlers.find((h) => h.type === "form")?.page_url;
  if (!one.row.form || !url) return <Say icon={ClipboardList} title="Nobody has sent the form yet">What people send appears here.</Say>;
  return (
    <Say icon={ClipboardList} title="Nobody has sent the form yet" actions={<><Button type="button" variant="outline" onClick={() => copyText(url, "The address")}>Copy the address</Button><Button asChild variant="outline"><a href={url} target="_blank" rel="noopener noreferrer">Open the form</a></Button></>}>
      Send people the address of the form, or show the form on a website.
    </Say>
  );
}

function List({ one, facts }: { one: One; facts: FormFacts }) {
  const { currentPath, go, id } = one;
  const [state, onState, open] = useListAddress(currentPath, go);
  const list = useSubmissions(id, state, !open.id);
  const { query } = list;
  const [exporting, setExporting] = useState(false);
  const nameOf = usePeople(list.rows.map((s) => s.by));
  if (open.id) return <OneSubmission one={one} facts={facts} state={state} open={open} />;
  const sender: ListColumn<Submission>[] = list.rows.some((s) => s.by) ? [{ id: "by", label: "Sent by", text: (s) => (s.by ? nameOf(s.by) : "Not signed in"), cell: (s) => (s.by ? nameOf(s.by) : <Quiet>Not signed in</Quiet>), width: 150 }] : [];
  const rowOf = (s: Submission): ListRow => ({
    id: s.id,
    name: sayDateAndHour(new Date(s.received_at)),
    href: linkTo(open.href(s.id)),
    onOpen: () => open.onOpen(s.id),
    line: [s.by && nameOf(s.by), cut(facts.questions.filter((q) => q.now).map((q) => inList(s, q)).filter((a) => !a.none).map((a) => a.text).join(", "))].filter(Boolean),
  });
  return (
    <>
      <ListPage
        {...list}
        within
        title="Submissions"
        nouns={["submission", "submissions"]}
        icon={ClipboardList}
        state={state}
        onState={onState}
        startSort={{ key: "received", dir: "desc" }}
        nameSorts={false}
        nameLabel="Received"
        columns={[RECEIVED, ...sender, ...facts.questions.map(columnOf)]}
        rowOf={rowOf}
        ranked={false}
        searchLabel="Search the answers"
        filters={[{ id: "received", label: "Received", kind: "days", options: list.choices("received") }]}
        emptyTitle="Nobody has sent the form yet"
        empty="What people send appears here."
        notes={
          <>
            {query.isRefetchError && <Note tone="error" title="The list could not be refreshed">{whyNot(query.error)} You see the submissions from {sayHour(new Date(query.dataUpdatedAt))}.</Note>}
            {state.q && facts.questions.some((q) => q.encrypted) && <p className="text-muted-foreground">Encrypted answers are not searched.</p>}
          </>
        }
        tools={
          <>
            <Button type="button" variant="outline" busy={query.isRefetching && "Reading…"} onClick={() => void query.refetch()}><RefreshCw aria-hidden />Refresh</Button>
            <Button type="button" variant="outline" onClick={() => setExporting(true)}><Download aria-hidden />Export…</Button>
          </>
        }
      />
      <Kept facts={facts} go={go} />
      {exporting && <ExportSheet one={one} facts={facts} search={listQuery({ ...state, page: 1 })} found={list.total} onClose={() => setExporting(false)} />}
    </>
  );
}

/** What people sent with the form of the automation (#3415). */
export function SubmissionsPart({ one }: { one: One }) {
  const { data: facts, error, refetch, isFetching } = useFormFacts(one.id);
  if (!facts) {
    if ((error as { status?: number } | null)?.status === NONE) return <Say icon={ClipboardList} title="It never had a form">What people send with a form appears here.</Say>;
    if (error && !isFetching) return <NotLoaded what="The submissions" still={whyNot(error)} onRetry={() => void refetch()} />;
    return <Loading label="Loading the submissions" />;
  }
  return (
    <>
      {!one.row.form && (
        <Note tone="warn" title="The form is not published, so nobody can send it">
          {facts.total > 0 && "What people sent before stays here. "}
          {one.writes && <Button type="button" variant="link" className="px-0" onClick={() => one.open("handlers")}>Publish it in Handlers</Button>}
        </Note>
      )}
      {facts.total === 0 ? <Nobody one={one} /> : <List one={one} facts={facts} />}
    </>
  );
}
