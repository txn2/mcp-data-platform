import { useState } from "react";
import { Plus, X } from "lucide-react";

import { toastWithUndo } from "@/api/changes";
import { changePageRefs, savePage, usePageRefs, usePagesRefresh, writeOf, type PageRef } from "@/api/portal/hooks/pages";
import type { KnowledgePage } from "@/api/portal/types";
import { Button, IconButton } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { ItemLink } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { CountedTitle, FindAmong } from "../parts/CardParts";
import type { Navigate } from "../parts/KnowledgeFrame";
import { KINDS, kindOfRef } from "../parts/refKinds";
import { Lines } from "../parts/RefLink";
import { messageOf } from "../parts/sending";
import { pathOf } from "../parts/targets";
import { Part } from "../parts/ThingPage";
import { AddRefs } from "./AddRefs";
import { withoutLink } from "./refLinks";
import { byKind, quoted, REFS_MAX } from "./words";

const FIRST = 5;
const FIND_FROM = 20;

/** Takes references off a page, with the way back. */
function useRefChanges(page: KnowledgePage) {
  const refresh = usePagesRefresh();
  const after = () => void refresh();
  const run = async (change: () => Promise<{ text: string; undo: () => Promise<unknown> }>, failed: string) => {
    try {
      const { text, undo } = await change();
      await refresh();
      toastWithUndo(text, undo, after);
    } catch (error) {
      toast({ text: `${failed}: ${messageOf(error)}` });
    }
  };
  return {
    takeOff: (ref: PageRef) => void run(async () => {
      const done = await changePageRefs(page.id, { remove: [ref.urn] });
      return { text: `${quoted(ref.label)} is taken out`, undo: () => changePageRefs(page.id, { add: done.remove }) };
    }, "It was not taken out"),
    takeOutLink: (ref: PageRef) => void run(async () => {
      const now = await savePage(page.id, page.current_version, { ...writeOf(page), body: withoutLink(page.body, ref), change_summary: `Took out the link to ${quoted(ref.label)}` });
      return { text: "The link is taken out of the text", undo: () => savePage(page.id, now.current_version, writeOf(page)) };
    }, "The link was not taken out"),
  };
}

type Changes = ReturnType<typeof useRefChanges>;

interface LineProps {
  item: PageRef;
  writes: boolean;
  changes: Changes;
  onNavigate: Navigate;
}

function Gone({ item, writes, changes }: LineProps) {
  const inText = item.source === "inline";
  return (
    <div className="grid justify-items-start">
      <span className="text-warn">It no longer exists{inText && ". Its link is in the text"}</span>
      {writes && inText && <Button type="button" variant="link" className="-ml-1 px-1" onClick={() => changes.takeOutLink(item)}>Take the link out</Button>}
    </div>
  );
}

function RefLine(props: LineProps) {
  const { item, writes, changes, onNavigate } = props;
  const path = item.exists ? pathOf(item.urn) : null;
  const { icon } = KINDS[kindOfRef(item.urn)] ?? {};
  return (
    <li className="flex items-start gap-2">
      <div className="min-w-0 flex-1">
        {path ? <ItemLink icon={icon} name={item.label} href={inBase(path)} onOpen={() => onNavigate(path)} /> : <bdi className="wrap-anywhere">{item.label}</bdi>}
        {!item.exists && <Gone {...props} />}
      </div>
      {writes && item.source === "manual" && <IconButton label={`Take out ${quoted(item.label)}`} onClick={() => changes.takeOff(item)}><X aria-hidden /></IconButton>}
    </li>
  );
}

function OfOneKind({ label, refs, ...rest }: { label: string; refs: PageRef[] } & Omit<LineProps, "item">) {
  const [all, setAll] = useState(false);
  return (
    <div>
      <h3 className="text-xs font-semibold text-muted-foreground">{label}</h3>
      <Lines label={label}>{(all ? refs : refs.slice(0, FIRST)).map((r) => <RefLine key={r.urn} item={r} {...rest} />)}</Lines>
      {refs.length > FIRST && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${refs.length}`}</Button>}
    </div>
  );
}

/** What it refers to, by kind, and a way to find one of many. */
function Refs({ refs, page, writes, onNavigate }: { refs: PageRef[]; page: KnowledgePage; writes: boolean; onNavigate: Navigate }) {
  const changes = useRefChanges(page);
  const [find, setFind] = useState("");
  const shown = refs.filter((r) => r.label.toLowerCase().includes(find.trim().toLowerCase()));
  if (refs.length === 0) return <p className="text-muted-foreground">{writes ? "Name the tables, reports and pages it is about. Then people and assistants find this page from there." : "Nothing yet."}</p>;
  return (
    <>
      <FindAmong count={refs.length} from={FIND_FROM} value={find} onChange={setFind} />
      {shown.length === 0 && <p role="status" className="text-muted-foreground">Nothing with this name.</p>}
      {byKind(shown).map((g) => <OfOneKind key={g.kind} label={g.label} refs={g.refs} writes={writes} changes={changes} onNavigate={onNavigate} />)}
    </>
  );
}

const NotYet = ({ failed, onAgain }: { failed: boolean; onAgain: () => void }) => (failed ? <NotLoaded small what="What it refers to" still="The page itself is right." onRetry={onAgain} /> : <Loading />);

const NONE: PageRef[] = [];

/** What the page refers to: the links in its text, and what somebody added. */
export function RefsCard({ page, writes, onNavigate }: { page: KnowledgePage; writes: boolean; onNavigate: Navigate }) {
  const { data, isError, refetch } = usePageRefs(page.id);
  const [adding, setAdding] = useState(false);
  const refs = data ?? NONE;
  const room = REFS_MAX - refs.filter((r) => r.source === "manual").length;
  const adds = writes && data !== undefined;
  const add = <Button type="button" variant="link" className="px-1" onClick={() => setAdding(true)}><Plus aria-hidden />Add</Button>;
  return (
    <Part title={<CountedTitle count={refs.length} act={adds && room > 0 && add}>It refers to</CountedTitle>}>
      {data ? <Refs refs={refs} page={page} writes={writes} onNavigate={onNavigate} /> : <NotYet failed={isError} onAgain={() => void refetch()} />}
      {adds && room <= 0 && <p className="text-muted-foreground">{REFS_MAX} are added, and there is no room for more. Take one out first.</p>}
      {adding && <AddRefs page={page.id} has={new Set(refs.map((r) => r.urn))} room={room} onClose={() => setAdding(false)} />}
    </Part>
  );
}
