import { useId, useRef, useState, type ReactNode } from "react";
import { Search, UserPlus } from "lucide-react";

import { hasWord, isLast, sayAccess, whoToAsk, type Access, type AccessRole } from "@/lib/access";
import { useAccessChanges, type AccessChanges } from "@/lib/accessChanges";
import { useRowCursor } from "@/lib/accessCursor";
import type { PickItem, PickSource } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { AddAccess } from "./access-add";
import { AccessQuestions, type Asking } from "./access-questions";
import { AccessRow } from "./access-row";
import { Button } from "./button";
import { Loading, LoadingRows, NotLoaded, Note } from "./say";

const FIND_FROM = 11;
const SHOWN = 20;

export interface AccessPanelProps extends AccessChanges {
  /** "Team", "People with access" */
  title: string;
  /** What is opened, in a sentence: "this project". */
  what: string;
  list: Access[];
  /** The one that may do most first. */
  roles: AccessRole[];
  canChange?: boolean;
  /** For a reader who cannot change it: "Only a lead can add or remove people." */
  readOnly?: string;
  /** Set where it is open to more than the list: "Anyone with an account here". */
  anyone?: string;
  loading?: boolean;
  failed?: boolean;
  onRetry?: () => void;
  /** Without it nobody can be added here. */
  add?: { source: PickSource; onAdd: (items: PickItem[], role: string) => Promise<unknown>; max?: number };
  /** What someone loses, or how they can still open it, one line each. */
  losing: (a: Access) => ReactNode[];
  onHandOver?: () => void;
}

/**
 * Who can open something people work in for a long time. The answer comes
 * first, in a sentence. Below it is everyone with access, also through
 * something else, with what each may do.
 */
export function AccessPanel({ title, loading, failed, onRetry, ...rest }: AccessPanelProps) {
  const heading = useId();
  return (
    <section aria-labelledby={heading} className="grid w-full min-w-0 grid-cols-[minmax(0,1fr)] gap-3 rounded-md border bg-card p-3.5">
      {loading || failed ? (
        <>
          <h3 id={heading} className="text-base font-semibold">{title}</h3>
          {failed ? <NotLoaded small what="The list" still="Nobody’s access has changed." onRetry={onRetry} /> : <Loading><LoadingRows rows={4} /></Loading>}
        </>
      ) : (
        <Loaded title={title} heading={heading} {...rest} />
      )}
    </section>
  );
}

const sayAdded = (items: PickItem[]) => {
  if (items.length) toast({ text: items.length === 1 ? `${items[0]!.name} added` : `${items.length} added` });
};

function Head({ title, id, onAdd }: { title: string; id: string; onAdd?: () => void }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h3 id={id} tabIndex={-1} data-access-start={onAdd ? undefined : true} className="text-base font-semibold outline-none">{title}</h3>
      {onAdd && <Button type="button" data-access-start onClick={onAdd}><UserPlus aria-hidden />Add people</Button>}
    </div>
  );
}

function Loaded({ title, heading, what, list, roles, canChange = false, readOnly, anyone, add, losing, onHandOver, ...changes }: Omit<AccessPanelProps, "loading" | "failed" | "onRetry"> & { heading: string }) {
  const [adding, setAdding] = useState(false);
  const [asking, setAsking] = useState<Asking>(null);
  const panel = useRef<HTMLDivElement>(null);
  const { busy, failure, setRole, remove, clear } = useAccessChanges(roles, changes);
  const here = list.filter((a) => !a.via);
  const from = useRowCursor(panel, here.map((a) => a.id), busy);
  const answer = sayAccess(list, roles, what, anyone);
  const adder = canChange ? add : undefined;
  const last = (a: Access) => isLast(list, a, roles);

  const change = (a: Access, role: string) => {
    if (a.you && a.role === roles[0]!.value) return setAsking({ ask: "lower", a, role });
    from(a.id);
    void setRole(a, role);
  };
  const added = (items: PickItem[]) => {
    setAdding(false);
    sayAdded(items);
    setTimeout(() => panel.current?.querySelector<HTMLElement>("[data-access-start]")?.focus());
  };
  const rowOf = (a: Access) => (
    <AccessRow
      key={`${a.id}/${a.via?.name ?? ""}`}
      a={a}
      roles={roles}
      canChange={canChange}
      busy={busy[a.id]}
      fixed={last(a) ? `Make someone else ${roles[0]!.needed} first` : undefined}
      onRole={(role) => change(a, role)}
      onRemove={() => setAsking({ ask: last(a) ? "last" : "remove", a })}
      onHandOver={onHandOver}
    />
  );
  return (
    <div ref={panel} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
      <Head title={title} id={heading} onAdd={adder && !adding ? () => { clear(); setAdding(true); } : undefined} />
      <p className="wrap-anywhere"><span className="text-base">{answer.opens}</span> <span className="text-muted-foreground">{answer.changes}</span></p>
      {failure && <Note tone="error">{failure}</Note>}
      {adding && adder && <AddAccess source={adder.source} roles={roles} max={adder.max} onAdd={adder.onAdd} onDone={added} refuse={(i) => (here.some((a) => a.id === i.id) ? "Has access already" : "")} />}
      <Lists list={list} roles={roles} row={rowOf} />
      {!canChange && readOnly && <p className="text-xs text-muted-foreground">{readOnly} {whoToAsk(list, roles)}</p>}
      <AccessQuestions asking={asking} what={what} list={list} roles={roles} losing={losing} onClose={() => setAsking(null)} onRemove={async (a) => { from(a.id); await remove(a); setAsking(null); }} onLower={(a, role) => { setAsking(null); from(a.id); void setRole(a, role); }} />
    </div>
  );
}

function Lists({ list, roles, row }: { list: Access[]; roles: AccessRole[]; row: (a: Access) => ReactNode }) {
  const [text, setText] = useState("");
  const typed = text.trim();
  const found = typed ? list.filter((a) => hasWord(a, roles, typed)) : list;
  return (
    <>
      {list.length >= FIND_FROM && (
        <div className="relative">
          <Search aria-hidden className="absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <input type="search" aria-label="Find a person" placeholder="Find a person" value={text} onChange={(e) => setText(e.target.value)} className="h-field w-full rounded-md border border-input bg-card pr-2.5 pl-8.5 text-field outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring" />
        </div>
      )}
      <p role="status" className={typed && found.length === 0 ? "text-muted-foreground wrap-anywhere" : "sr-only"}>{typed && (found.length ? `${found.length} found` : <>Nobody here is called “{typed}”.</>)}</p>
      <Rows title="Added here" list={found.filter((a) => !a.via)} row={row} />
      <Rows title="From somewhere else" list={found.filter((a) => a.via)} row={row} />
    </>
  );
}

function Rows({ title, list, row }: { title: string; list: Access[]; row: (a: Access) => ReactNode }) {
  const [all, setAll] = useState(false);
  const rows = useRef<HTMLUListElement>(null);
  if (list.length === 0) return null;
  const showAll = () => {
    setAll(true);
    // The button goes away, so the cursor waits on the list.
    rows.current?.focus();
  };
  return (
    <div className="min-w-0">
      <h4 className="text-xs font-semibold">{title} <span className="font-normal text-muted-foreground">{list.length.toLocaleString("en-US")}</span></h4>
      <ul ref={rows} tabIndex={-1} aria-label={title} className="outline-none">{list.slice(0, all ? undefined : SHOWN).map(row)}</ul>
      {list.length > SHOWN && !all && <Button type="button" variant="link" className="px-0" onClick={showAll}>Show all {list.length.toLocaleString("en-US")}</Button>}
    </div>
  );
}
