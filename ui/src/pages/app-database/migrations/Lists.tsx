import { useState } from "react";
import { ChevronDown, ChevronRight, CircleX } from "lucide-react";

import type { Migration, MigrationEvent } from "@/api/appdb/migrations";
import { useNames } from "@/api/portal/hooks/names";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Part } from "../Part";
import { Button } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { sayDateAndHour, sayDuration } from "@/lib/values";
import { Few, withCount } from "@/pages/connections/parts";
import { isWaiting, sayEvent, whoActed } from "./story";

const FEW = 8;
const FEW_EVENTS = 5;
const SEARCHED = 12;

export interface Opened {
  version: number | null;
  set: (version: number | null) => void;
}

const nobody = "Someone";
/** The record's own words for it, said already with who did it. */
const BY_RELEASE = "application release";
const personOf = (who = "") => whoActed(who).person;

/** Who did it, and with which application when it was a release: the record holds both in one text. */
function sayWho(who: string | undefined, names: Record<string, string>): string {
  const { person, application } = whoActed(who);
  const name = names[person.toLowerCase()] || person || nobody;
  return application ? `${name} with a release of “${application}”` : name;
}
const at = (when?: string) => (when ? sayDateAndHour(new Date(when)) : "");

function whenAndWho(m: Migration, names: Record<string, string>): string {
  const [did, when, who] = isWaiting(m) ? ["Added", m.created_at, m.author] : ["Applied", m.applied_at, m.applied_by];
  return [did, at(when), who && `by ${sayWho(who, names)}`].filter(Boolean).join(" ");
}

function MigrationRow({ migration: m, names, opened }: { migration: Migration; names: Record<string, string>; opened: Opened }) {
  const open = opened.version === m.version;
  const Arrow = open ? ChevronDown : ChevronRight;
  return (
    <li id={`migration-${m.version}`} className="border-b last:border-b-0">
      <Button variant="ghost" wrap aria-expanded={open} onClick={() => opened.set(open ? null : m.version)} className="h-auto min-h-11 w-full items-start justify-start gap-2 px-1 py-2 text-left font-normal">
        <Arrow aria-hidden className="mt-0.5 size-4 shrink-0" />
        <span className="min-w-0 flex-1">
          <span className="block wrap-anywhere"><b>{m.version}</b> {m.name}</span>
          <span className="block text-xs wrap-anywhere text-muted-foreground">{whenAndWho(m, names)}</span>
        </span>
        {m.state === "drift" && <span className="flex shrink-0 items-center gap-1 text-destructive"><CircleX aria-hidden className="size-4" />Not the same</span>}
      </Button>
      {open && (
        <div className="grid gap-3 pb-3 pl-7">
          {!m.transactional && <p>It runs by itself, outside a transaction. That way the table can be used while an index is made. It cannot be tried first, and if it fails halfway, a part of it can stay.</p>}
          <CodeBlock title="What it does" text={m.up} language="SQL" />
          {m.down ? <CodeBlock title="How it is taken back" text={m.down} language="SQL" /> : <p><b>It cannot be taken back.</b> It has no SQL for that.</p>}
        </div>
      )}
    </li>
  );
}

/** Migrations of one state. Each opens to its SQL. */
export function MigrationsCard({ title, migrations, opened }: { title: string; migrations: Migration[]; opened: Opened }) {
  const [text, setText] = useState("");
  const names = useNames(migrations.flatMap((m) => [personOf(m.author), personOf(m.applied_by)]));
  if (migrations.length === 0) return null;
  const wanted = text.trim().toLowerCase();
  const found = migrations.filter((m) => `${m.version} ${m.name}`.toLowerCase().includes(wanted));
  // One that a link opens is shown wherever it stands in the list.
  const place = found.findIndex((m) => m.version === opened.version);
  return (
    <Part title={withCount(title, migrations.length)}>
      {migrations.length > SEARCHED && <SearchInput value={text} onChange={(e) => setText(e.target.value)} placeholder="Search migrations" aria-label={`Search migrations: ${title.toLowerCase()}`} />}
      {found.length === 0 && <p>No migration matches. <Button variant="link" size="text" onClick={() => setText("")}>Clear the search</Button></p>}
      <Few key={place >= FEW ? "far" : "near"} items={found} few={Math.max(FEW, place + 1)} label={title} idOf={(m) => String(m.version)}>{(m) => <MigrationRow migration={m} names={names} opened={opened} />}</Few>
    </Part>
  );
}

/** What was done with the migrations, the last first. */
export function HistoryCard({ events, migrations }: { events: MigrationEvent[]; migrations: Migration[] }) {
  const names = useNames(events.map((e) => personOf(e.actor)));
  if (events.length === 0) return null;
  const called = new Map(migrations.map((m) => [m.version, m.name]));
  return (
    <Part title="History">
      <Few items={events} few={FEW_EVENTS} label="History" idOf={(e) => `${e.at}/${e.event}/${e.version}`}>
        {(e) => (
          <li className="border-b py-2 last:border-b-0">
            <span className="flex items-start gap-1.5 wrap-anywhere">
              {e.event === "failed" && <CircleX aria-hidden className="mt-0.5 size-4 shrink-0 text-destructive" />}
              <span className="min-w-0">{sayWho(e.actor, names)} {sayEvent(e.event)} <b>{e.version}</b> {called.get(e.version ?? 0)}</span>
            </span>
            <span className="block text-xs text-muted-foreground">{at(e.at)}{e.duration_ms ? `, took ${sayDuration(e.duration_ms)}` : ""}</span>
            {e.detail && e.detail !== BY_RELEASE && <span className="block text-xs wrap-anywhere text-muted-foreground">{e.detail}</span>}
          </li>
        )}
      </Few>
    </Part>
  );
}
