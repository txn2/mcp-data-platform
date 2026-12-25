import { useState, type ReactNode } from "react";

import { releasePicture, useReleaseMoves, type ReleaseMove, type ReleaseRow } from "@/api/sites/releases";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { sayCount } from "@/lib/values";
import { PersonName } from "../frame/SiteHead";
import { PageLink, Quiet } from "../parts";
import { SitePicture } from "../promote/SitePicture";
import { toRelease, type Navigate } from "../words";
import { Maker } from "./ReleaseLine";
import { DECIDED, sayKept, sayMove, sayOrigin } from "./sayRelease";

const LONG_NOTE = 420;

/** The start page and the note: what the release is, at a glance. */
export function Start({ site, release: r }: { site: string; release: ReleaseRow }) {
  const [whole, setWhole] = useState(false);
  const note = r.note.trim();
  const long = note.length > LONG_NOTE;
  // The environment most people see, where there is a picture of more than one.
  const environment = r.pictures[r.pictures.length - 1];
  return (
    <Card className="flex-row flex-wrap items-start gap-4 px-4">
      {!r.deleted && <SitePicture src={environment && releasePicture(site, r.number, environment)} alt={`The start page in release ${r.number}`} className="w-55 max-md:w-full" />}
      <div className="grid min-w-55 flex-1 justify-items-start gap-1">
        <p className="whitespace-pre-line wrap-anywhere">{note ? (long && !whole ? `${note.slice(0, LONG_NOTE).trimEnd()}…` : note) : <Quiet>No note</Quiet>}</p>
        {long && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={whole} onClick={() => setWhole(!whole)}>{whole ? "Show less" : "Show the whole note"}</Button>}
      </div>
    </Card>
  );
}

const Line = ({ label, children }: { label: string; children: ReactNode }) => <div className="grid grid-cols-[6.5rem_minmax(0,1fr)] gap-3"><dt className="text-muted-foreground">{label}</dt><dd className="min-w-0 wrap-anywhere">{children}</dd></div>;

export function About({ site, release: r, onNavigate }: { site: string; release: ReleaseRow; onNavigate: Navigate }) {
  return (
    <SectionCard title="About">
      <dl className="grid gap-2">
        <Line label="Published"><When at={r.created_at} />, by <Maker release={r} /></Line>
        <Line label="Made from">{sayOrigin(r.origin) || "Files that were published"}</Line>
        {r.base ? <Line label="Based on"><PageLink to={toRelease(site, r.base)} onNavigate={onNavigate}>Release {sayCount(r.base)}</PageLink></Line> : null}
        {!r.deleted && <Line label="Kept because">{sayKept(r)}</Line>}
      </dl>
    </SectionCard>
  );
}

const FEW = 5;

export function Moves({ site, release: r }: { site: string; release: ReleaseRow }) {
  const read = useReleaseMoves(site, r.number);
  return (
    <SectionCard title="History">
      {read.data ? <MoveList moves={read.data.deployments} release={r} /> : <Unread failed={read.isError} onRetry={() => void read.refetch()} />}
    </SectionCard>
  );
}

function Unread({ failed, onRetry }: { failed: boolean; onRetry: () => void }) {
  return failed ? <NotLoaded small what="The history of the release" onRetry={onRetry} /> : <Loading label="Loading the history"><LoadingRows rows={2} /></Loading>;
}

function MoveList({ moves, release: r }: { moves: ReleaseMove[]; release: ReleaseRow }) {
  const [all, setAll] = useState(false);
  if (moves.length === 0 && !r.deleted) return <p className="text-muted-foreground">It was in no environment yet.</p>;
  return (
    <>
      <ol className="grid gap-3">
        {r.deleted && <li><b className="font-semibold">The files were deleted</b><Quiet className="block"><When at={r.deleted} /></Quiet></li>}
        {(all ? moves : moves.slice(0, FEW)).map((m, i) => (
          <li key={i} className="wrap-anywhere">
            <b className="font-semibold">{sayMove(m, r.number)}</b>
            <Quiet className="block"><When at={m.created_at} />{m.actor && <>, by <PersonName email={m.actor} /></>}{m.decided_by && DECIDED[m.decided_by] && <span className="block">{DECIDED[m.decided_by]}</span>}</Quiet>
          </li>
        ))}
      </ol>
      {moves.length > FEW && <Button type="button" variant="link" className="mt-2 -ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(moves.length)}`}</Button>}
    </>
  );
}
