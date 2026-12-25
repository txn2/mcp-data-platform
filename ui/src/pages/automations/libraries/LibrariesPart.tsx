import { useState } from "react";
import { BookOpen, ChevronDown, ChevronRight, CircleX, Plug } from "lucide-react";

import { useLibraries, type UsedLibrary } from "@/api/automations/libraries";
import type { SaidVersion } from "@/api/automations/versions";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { LoadingRows, Note, NotLoaded, Say } from "@/components/ui/say";
import { ItemLink, When } from "@/components/ui/values";
import { plural, sayCount } from "@/lib/values";
import { hasDraft } from "../code/draft";
import type { One } from "../page/useOne";
import { Few } from "../parts/Few";
import { usePeople } from "../parts/useYou";
import { linkTo, toAutomation } from "../routes";
import { UseVersion } from "./UseVersion";
import { WhatIsNew } from "./WhatIsNew";

const FUNCTIONS = 6;

const newerOf = (l: UsedLibrary) => l.newer ?? [];
const canMove = (l: UsedLibrary) => newerOf(l).length > 0 && l.problem !== "not_trusted";

function State({ library: l }: { library: UsedLibrary }) {
  if (l.problem === "missing") return <Badge variant="danger">Deleted</Badge>;
  if (l.problem === "not_trusted") return <Badge variant="danger">No longer trusted</Badge>;
  const n = newerOf(l).length;
  if (n > 0) return <Badge variant="warning">{plural(n, "newer version")}</Badge>;
  return l.newest > 0 ? <Badge variant="success">Newest version</Badge> : null;
}

function sayProblem({ problem, vendor, version }: UsedLibrary, library: boolean): string {
  switch (problem) {
    case "missing": return `This library does not exist any more. The ${library ? "library" : "automation"} cannot run until its code does without it.`;
    case "not_trusted": return `It keeps using version ${sayCount(version)}. A newer version can be used when a connection to ${vendor ?? "the vendor"} is trusted again.`;
    case "hidden": return "You cannot open this library, so newer versions are not shown.";
    default: return "";
  }
}

function sayUses(l: UsedLibrary, nameOf: (email: string) => string) {
  const [newest] = newerOf(l);
  const from = l.vendor ? ` From the vendor ${l.vendor}.` : l.owner ? ` By ${nameOf(l.owner) === "You" ? "you" : nameOf(l.owner)}.` : "";
  return <>Uses version {sayCount(l.version)}.{newest && <> The newest is version {sayCount(l.newest)}, from <When at={newest.saved_at} />.</>}{from}</>;
}

function Functions({ names }: { names: string[] }) {
  const more = names.length - FUNCTIONS;
  return <p className="text-xs text-muted-foreground wrap-anywhere">Functions that it uses: <code className="font-mono">{names.slice(0, FUNCTIONS).join(", ")}</code>{more > 0 && ` and ${sayCount(more)} more`}</p>;
}

function News({ versions, nameOf, name }: { versions: SaidVersion[]; nameOf: (email: string) => string; name: string }) {
  const [open, setOpen] = useState(false);
  const Icon = open ? ChevronDown : ChevronRight;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      <Button type="button" variant="link" className="justify-self-start px-0" aria-expanded={open} aria-label={`What is new in ${name}`} onClick={() => setOpen(!open)}><Icon aria-hidden />What is new</Button>
      {open && <WhatIsNew versions={versions} nameOf={nameOf} />}
    </div>
  );
}

const iconOf = (l: UsedLibrary) => (l.problem ? CircleX : l.vendor ? Plug : BookOpen);

function Name({ library: { id, name, display_name: title = name }, one }: { library: UsedLibrary; one: One }) {
  if (!id) return <b className="font-medium wrap-anywhere">{title}</b>;
  const to = toAutomation(id, undefined, one.base);
  return <ItemLink name={title} href={linkTo(to)} onOpen={() => one.go(to)} />;
}

function Row({ library: l, one, nameOf, onUse }: { library: UsedLibrary; one: One; nameOf: (email: string) => string; onUse: () => void }) {
  const newer = newerOf(l);
  const Icon = iconOf(l);
  const problem = sayProblem(l, one.row.library);
  return (
    <li className="flex flex-wrap items-start gap-x-3 gap-y-2 border-t py-3 first:border-t-0">
      <Icon aria-hidden className="mt-1 size-4 shrink-0 text-muted-foreground" />
      <div className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)] gap-0.5">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1"><Name library={l} one={one} /><State library={l} /></div>
        <p className="text-xs text-muted-foreground wrap-anywhere">{sayUses(l, nameOf)}</p>
        <Functions names={l.functions} />
        {problem && <p className="text-xs text-muted-foreground wrap-anywhere">{problem}</p>}
        {newer.length > 0 && <News versions={newer} nameOf={nameOf} name={l.display_name || l.name} />}
      </div>
      {one.writes && canMove(l) && <Button type="button" variant="outline" className="max-md:w-full" onClick={onUse}>{newer.length === 1 ? `Use version ${sayCount(l.newest)}…` : "Use a newer version…"}</Button>}
    </li>
  );
}

function sayAll(list: UsedLibrary[]): string {
  const [n, behind] = [list.length, list.filter(canMove).length];
  const all = plural(n, "library", "libraries");
  if (behind > 0) return `${all}. ${behind === n ? (n === 1 ? "It has" : "All have") : behind === 1 ? "One has" : `${sayCount(behind)} have`} a newer version.`;
  if (list.some((l) => l.problem)) return `${all}.`;
  return n === 1 ? `${all}, in its newest version.` : `${all}, all in their newest version.`;
}

const LISTED = 20;

function List({ one, list }: { one: One; list: UsedLibrary[] }) {
  const { row, id, full } = one;
  const nameOf = usePeople(list.flatMap((l) => [l.owner, ...newerOf(l).map((v) => v.saved_by)]));
  const [using, setUsing] = useState<UsedLibrary | null>(null);
  const sorted = [...list].sort((a, b) => Number(newerOf(b).length > 0) - Number(newerOf(a).length > 0));
  return (
    <>
      <p><b className="font-semibold">{sayAll(list)}</b>{list.some(canMove) && ` ${row.library ? "This library" : "The automation"} stays with the version it uses until someone changes that.`}</p>
      {one.writes && hasDraft(id, full.source) && <Note title="Source has changes that are not saved.">This list is about the saved code.</Note>}
      <Few items={sorted} most={LISTED}>{(shown) => <ul>{shown.map((l) => <Row key={`${l.name}@${l.version}`} library={l} one={one} nameOf={nameOf} onUse={() => setUsing(l)} />)}</ul>}</Few>
      {using && <UseVersion one={one} library={using} nameOf={nameOf} onClose={() => setUsing(null)} />}
    </>
  );
}

/** The libraries that the code loads, and taking a newer version of one (#3422). */
export function LibrariesPart({ one }: { one: One }) {
  const { data, isError, refetch } = useLibraries(one.id);
  const body = () => {
    if (isError) return <NotLoaded small what="The versions" still="The automation runs as before." onRetry={() => void refetch()} />;
    if (!data) return <LoadingRows rows={3} />;
    if (data.libraries.length === 0) return <Say icon={BookOpen} title={one.row.library ? "It uses no other library" : "It uses no library"}>A library holds functions that several automations share.</Say>;
    return <List one={one} list={data.libraries} />;
  };
  return <DocumentCard title="Libraries">{body()}</DocumentCard>;
}
