import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Plus } from "lucide-react";

import { giveAccess, takeAccess, useGrants, type Grant } from "@/api/automations/access";
import { again, one as keyOf } from "@/api/automations/keys";
import { useOverview, type Overview } from "@/api/automations/one";
import { toastWithUndo } from "@/api/changes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Person } from "@/components/patterns/Person";
import { Button } from "@/components/ui/button";
import { SearchInput } from "@/components/patterns/SearchInput";
import { DocumentCard } from "@/components/ui/document-parts";
import { LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { useIsMobile } from "@/hooks/useIsMobile";
import { plural, sayCount, sayWhen } from "@/lib/values";
import type { One } from "../page/useOne";
import { usePeople } from "../parts/useYou";
import { quoted, whyNot } from "../words";
import { idOfGrant, isGone, KIND, nameOfGrant, sayKinds, sayRemoved, sayWhoItIs } from "./accessWords";
import { GiveAccess } from "./GiveAccess";

const STEP = 40;
const SEARCH_FROM = 10;

/** Who can change it: the owner and administrators, or only they. */
function sayOwners({ row, nameOf }: One): string {
  return row.owner ? `${nameOf(row.owner)} and administrators` : "Only administrators";
}

function GrantRow({ grant: g, by, onRemove }: { grant: Grant; by: string; onRemove: () => void }) {
  const phone = useIsMobile();
  const Icon = isGone(g) ? KIND.deleted_key.icon : KIND[g.principal_kind].icon;
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 border-t py-2.5 first:border-t-0">
      <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />
      <div className="min-w-0 flex-1 basis-40">
        <b className="font-medium wrap-anywhere">{nameOfGrant(g)}</b>
        <p className="text-xs text-muted-foreground wrap-anywhere">{KIND[g.principal_kind].name}. {sayWhoItIs(g)}</p>
        <p className="text-xs text-muted-foreground wrap-anywhere">Given by {by === "You" ? "you" : by}, <When at={g.created_at} /></p>
      </div>
      <Button type="button" variant="link" aria-label={`Remove access of ${nameOfGrant(g)}`} onClick={onRemove}>{phone ? "Remove…" : "Remove access…"}</Button>
    </li>
  );
}

function List({ grants, nameOf, onRemove }: { grants: Grant[]; nameOf: (email: string) => string; onRemove: (g: Grant) => void }) {
  const [words, setWords] = useState("");
  const [most, setMost] = useState(STEP);
  const found = grants.filter((g) => `${nameOfGrant(g)} ${g.principal} ${KIND[g.principal_kind].name}`.toLowerCase().includes(words.trim().toLowerCase()));
  const rest = found.length - most;
  return (
    <>
      {grants.length > SEARCH_FROM && <SearchInput aria-label="Search who has access" placeholder="Search" value={words} onChange={(e) => { setWords(e.target.value); setMost(STEP); }} />}
      {words && found.length > 0 && <p role="status" className="text-xs text-muted-foreground">{sayCount(found.length)} of {sayCount(grants.length)}</p>}
      {found.length === 0 ? <Say title="Nothing fits" actions={<Button type="button" variant="outline" onClick={() => setWords("")}>Show all</Button>}>Search for another word.</Say> : (
        <ul>{found.slice(0, most).map((g) => <GrantRow key={idOfGrant(g)} grant={g} by={nameOf(g.granted_by)} onRemove={() => onRemove(g)} />)}</ul>
      )}
      {rest > 0 && <p className="flex flex-wrap items-center gap-2"><span className="text-xs text-muted-foreground">{sayCount(most)} of {sayCount(found.length)} are shown.</span><Button type="button" variant="outline" onClick={() => setMost(most + STEP)}>Show {sayCount(Math.min(STEP, rest))} more</Button></p>}
    </>
  );
}

function RemoveQuestion({ one: { id }, grant: g, onClose }: { one: One; grant: Grant; onClose: () => void }) {
  const qc = useQueryClient();
  const after = () => void again(qc, [...keyOf(id), "grants"]);
  const yes = async () => {
    const refused = await takeAccess(id, g).then(() => null, (err: unknown) => err);
    if (refused) throw new Error(`The access was not removed. ${whyNot(refused)}`);
    onClose();
    after();
    // A key that was deleted cannot be given anything again.
    toastWithUndo(`The access of ${quoted(nameOfGrant(g))} is removed`, isGone(g) ? undefined : () => giveAccess(id, [g]), after);
  };
  return <ConfirmDialog open onOpenChange={onClose} title={`Remove access of ${quoted(nameOfGrant(g), 80)}?`} description={sayRemoved(g)} confirmLabel="Remove access" busyLabel="Removing…" onConfirm={yes} />;
}

/** A library is for everybody: nobody is given anything. */
const LibraryAccess = ({ one }: { one: One }) => (
  <DocumentCard title="Who can use it">
    <p><b className="font-semibold">Every automation can use this library.</b> Everyone who is signed in can read its code.</p>
    <p className="text-muted-foreground">{sayOwners(one)} can change it.</p>
  </DocumentCard>
);

function WhoCan({ one }: { one: One }) {
  const { data, isError, refetch } = useGrants(one.id);
  const grants = data?.data ?? [];
  const nameOf = usePeople(grants.map((g) => g.granted_by));
  const [giving, setGiving] = useState(false);
  const [removing, setRemoving] = useState<Grant | null>(null);
  const body = () => {
    if (isError) return <NotLoaded small what="Who has access" still="Nobody’s access has changed." onRetry={() => void refetch()} />;
    if (!data) return <LoadingRows rows={3} />;
    return (
      <>
        <p><b className="font-semibold">{sayOwners(one)} can change it and run it.</b> {grants.length > 0 ? `${sayKinds(grants)} access too: they can run it, and they see everything about the runs that they started.` : "Nobody else can run it."}</p>
        <p className="text-muted-foreground">Everyone who is signed in can find it, read its code, and see when it ran and how each run ended.</p>
        {grants.length > 0 && <List grants={grants} nameOf={nameOf} onRemove={setRemoving} />}
      </>
    );
  };
  return (
    <DocumentCard title="Who can use it" tools={data && <Button type="button" variant="outline" onClick={() => setGiving(true)}><Plus aria-hidden />Give access…</Button>}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2">{body()}</div>
      {giving && <GiveAccess one={one} grants={grants} onClose={() => setGiving(false)} />}
      {removing && <RemoveQuestion one={one} grant={removing} onClose={() => setRemoving(null)} />}
    </DocumentCard>
  );
}

const LONG_AGO = 60 * 24 * 60 * 60 * 1000;

/** When the owner was here last, and what goes on without them. */
function Seen({ one: { row, nameOf }, seen }: { one: One; seen: Overview }) {
  const at = seen.owner_signed_in_at;
  const left = !at || Date.now() - Date.parse(at) > LONG_AGO;
  const starts = !row.library && row.starts.length > 0;
  return (
    <>
      <p className="text-xs text-muted-foreground">{at ? `Last signed in ${sayWhen(new Date(at))}` : "Has not signed in here"}</p>
      {left && starts && <p className="text-muted-foreground">It still runs as planned, with the access that {nameOf(row.owner)} had when it was last saved.</p>}
    </>
  );
}

function Owner({ one }: { one: One }) {
  const { row, admin, ask } = one;
  const seen = useOverview(one.id).data;
  return (
    <DocumentCard title="Owner" tools={admin && <Button type="button" variant="outline" onClick={() => ask("owner")}>{row.owner ? "Change…" : "Choose…"}</Button>}>
      <div className="grid gap-2">
        {row.owner ? <Person email={row.owner} showEmail /> : <p><b className="font-semibold">It has no owner.</b> Only administrators can change it.</p>}
        {row.owner && seen && <Seen one={one} seen={seen} />}
        {!admin && <p className="text-muted-foreground">Only an administrator can change the owner.</p>}
      </div>
    </DocumentCard>
  );
}

const StillUsed = ({ used, onShow }: { used: number; onShow: () => void }) => (
  <DocumentCard title="Delete">
    <p className="mb-3"><b className="font-semibold">This library cannot be deleted while automations use it.</b> {plural(used, "automation")} {used === 1 ? "does" : "do"}.</p>
    <Button type="button" variant="outline" onClick={onShow}>Show the automations</Button>
  </DocumentCard>
);

function Delete({ one: { id, row: { library, state }, ask, open } }: { one: One }) {
  const used = useOverview(id).data?.used_by ?? 0;
  if (library && used > 0) return <StillUsed used={used} onShow={() => open("used-by")} />;
  const on = !library && state !== "off" && state !== "outdated";
  return (
    <DocumentCard title="Delete">
      <div className="grid gap-2">
        <p>{library ? "The library and all its versions are deleted. No automation uses it." : "Its code, versions, runs and memory are deleted, and nothing starts it any more. Files that it wrote stay."}</p>
        {on && <p className="text-muted-foreground">To stop it for a while, turn it off. Everything stays then.</p>}
        <div className="flex flex-wrap gap-2">
          {on && <Button type="button" variant="outline" onClick={() => ask("off")}>Turn off…</Button>}
          <Button type="button" variant="outline" className="text-destructive" onClick={() => ask("delete")}>Delete…</Button>
        </div>
      </div>
    </DocumentCard>
  );
}

/** Who can run it, whose it is, and deleting it (#3421). */
export function AccessPart({ one }: { one: One }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-[minmax(0,1fr)_22rem]">
      {one.row.library ? <LibraryAccess one={one} /> : <WhoCan one={one} />}
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3"><Owner one={one} /><Delete one={one} /></div>
    </div>
  );
}
