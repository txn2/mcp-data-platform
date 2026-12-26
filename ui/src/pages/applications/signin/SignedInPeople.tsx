import { useState } from "react";
import { LogOut, Users } from "lucide-react";

import { hostOf, useSignedIn, useSignInServices, useSignOut, type SignedIn } from "@/api/applications/signIn";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Pager } from "@/components/patterns/Pager";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { IN_LINE } from "@/components/ui/in-text";
import { When } from "@/components/ui/values";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { plural } from "@/lib/values";
import type { AppPage } from "../page/asks";

const SEARCH_FROM = 8;

function Person({ who, onOut }: { who: SignedIn; onOut: () => void }) {
  const name = who.name || who.email || "Person without a name";
  return (
    <li className="flex items-start justify-between gap-3 py-2.5">
      <span className="grid min-w-0">
        <b className="wrap-anywhere">{name}</b>
        <span className="text-xs text-muted-foreground wrap-anywhere">{who.name && who.email ? who.email : who.name || who.email ? "" : `ID ${who.subject} in the sign-in service`}</span>
        <span className="text-xs text-muted-foreground">Active <When at={who.last_seen_at} className={IN_LINE} />. Signed in <When at={who.created_at} className={IN_LINE} />.</span>
      </span>
      <Button type="button" variant="ghost" aria-label={`Sign out ${name}`} onClick={onOut}>Sign out…</Button>
    </li>
  );
}

type List = ReturnType<typeof useSignedIn>;

/** The people, a page at a time, and the way to find one. */
function People({ list, state, onState, onOut }: { list: List; state: ListState; onState: (next: ListState) => void; onOut: (who: SignedIn) => void }) {
  const { rows, total, all = 0, perPage = 0, query } = list;
  if (!query.data) return query.isError ? <NotLoaded small what="The signed-in people" onRetry={list.onAgain} /> : <Loading />;
  if (all === 0) return <Say small icon={Users} title="Nobody is signed in">People appear here after they sign in to the application.</Say>;
  return (
    <>
      {(all > SEARCH_FROM || state.q) && <SearchInput type="search" placeholder="Search names and email addresses" aria-label="Search names and email addresses" value={state.q} maxLength={200} onChange={(e) => onState({ ...state, q: e.target.value, page: 1 })} />}
      {rows.length === 0 && <p>Nobody matches “{state.q}”. <Button type="button" variant="link" size="text" onClick={() => onState(EMPTY_LIST)}>Clear the search</Button></p>}
      <ul aria-label="Signed-in people" className="divide-y">{rows.map((who) => <Person key={who.id} who={who} onOut={() => onOut(who)} />)}</ul>
      {total > perPage && <Pager page={state.page} perPage={perPage} total={total} failed={list.pageFailed} onPage={(page) => onState({ ...state, page })} />}
    </>
  );
}

const AGAIN = "to sign in again at the next click. Text that is not saved can be lost.";

/** `who` is null for everyone. */
function SignOut({ who, all, app, environment, onClose }: { who: SignedIn | null; all: number; app: string; environment: string; onClose: () => void }) {
  const out = useSignOut(app, environment);
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={who ? `Sign out ${who.name || who.email || "this person"}?` : `Sign out ${all} people?`}
      description={who ? `This person has ${AGAIN}` : `They have ${AGAIN}`}
      destructive
      confirmLabel={who ? "Sign out" : "Sign everyone out"}
      onConfirm={async () => { await out.mutateAsync(who); onClose(); }}
    />
  );
}

/** Who is signed in without a portal account (#3372). */
export function SignedInPeople({ id, environment, onClose }: AppPage & { environment: string; onClose: () => void }) {
  const [state, setState] = useState(EMPTY_LIST);
  const list = useSignedIn(id, environment, state);
  const service = useSignInServices(id, true).data?.of[environment];
  // null asks about everyone.
  const [asked, setAsked] = useState<SignedIn | null | undefined>();
  const { all = 0 } = list;
  const through = service ? `, through ${hostOf(service.issuer)}` : "";
  return (
    <Sheet
      open
      title={`Signed-in people in ${environment}`}
      about={all > 0 && `${plural(all, "person", "people")}${through}`}
      onClose={onClose}
      dirty={false}
      startAt="title"
      footer={<>{all > 1 && <Button type="button" variant="outline" onClick={() => setAsked(null)}><LogOut aria-hidden />Sign everyone out…</Button>}<Button type="button" variant="outline" onClick={onClose}>Close</Button></>}
    >
      <People list={list} state={state} onState={setState} onOut={setAsked} />
      {asked !== undefined && <SignOut who={asked} all={all} app={id} environment={environment} onClose={() => setAsked(undefined)} />}
    </Sheet>
  );
}
