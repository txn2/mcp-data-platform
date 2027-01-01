import { useState } from "react";
import { Database, Download, Link, RotateCcw, Workflow } from "lucide-react";

import type { Application, ApplicationDetail, Release } from "@/api/applications/types";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { IN_LINE } from "@/components/ui/in-text";
import { When } from "@/components/ui/values";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { plural } from "@/lib/values";
import { ChangeList, KIND_ICON, type Line } from "../moves/Changes";
import { mayMove, type AppPage } from "../page/asks";
import { byAssistant, nameOfChange, pageOf, sayVersions } from "../words";

const LONG_NOTE = 240;

/** What a release changed, the migrations first. */
export function linesOf({ changes }: Release, { parts }: Pick<ApplicationDetail, "parts">): Line[] {
  const names = new Map(parts.map((p) => [p.id, p.name]));
  const migration = (what: string) => (n: number): Line => ({ id: `${what}${n}`, icon: Database, name: `Migration ${n}`, what });
  return [
    ...(changes?.applied ?? []).map(migration("applied")),
    ...(changes?.reverted ?? []).map(migration("reversed")),
    ...(changes?.parts ?? []).map((p) => ({ id: `${p.kind}:${p.part_id}`, icon: KIND_ICON[p.kind], name: nameOfChange({ kind: p.kind, id: p.part_id, name: names.get(p.part_id) }), what: sayVersions(p) })),
  ];
}

/** Every environment that runs a newer one can go back to it. */
const backTo = ({ environments }: Application, number: number) => environments.filter((e) => e.release > number);

function menuOf(page: AppPage, { number }: Release): Action[][] {
  const { detail, id, admin, go, ask } = page;
  return [
    backTo(detail.application, number).filter((e) => mayMove(page, e.name)).map((e) => ({ id: `back-${e.name}`, label: `Roll back ${e.name} to release ${number}…`, icon: RotateCcw, onSelect: () => ask({ is: "rollback", environment: e.name, to: number }) })),
    [
      { id: "flow", label: "Show the flow", icon: Workflow, onSelect: () => go(pageOf(id, "flow", `?version=${number}`)) },
      ...(admin ? [{ id: "export", label: "Export…", hint: "A file for another portal", icon: Download, onSelect: () => ask({ is: "export", release: number }) }] : []),
      { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(pageOf(id, "releases", `?q=${number}`))) },
    ],
  ];
}

function NoteText({ note }: { note?: string }) {
  const [whole, setWhole] = useState(false);
  if (!note) return <p className="text-muted-foreground">No note</p>;
  const long = note.length > LONG_NOTE;
  return (
    <div>
      <p className="max-w-[80ch] whitespace-pre-line wrap-anywhere">{long && !whole ? `${note.slice(0, LONG_NOTE).trimEnd()}…` : note}</p>
      {long && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={whole} onClick={() => setWhole(!whole)}>{whole ? "Show less" : "Show the whole note"}</Button>}
    </div>
  );
}

function Tags({ release: { action, environments, changes } }: { release: Release }) {
  return (
    <>
      {(environments ?? []).map((e) => <Badge key={e}>In {e}</Badge>)}
      {action === "import" && <Badge variant="secondary">Imported</Badge>}
      {(changes?.forced?.length ?? 0) > 0 && <Badge variant="outline" className="text-warn">Released although a site does not work with it</Badge>}
    </>
  );
}

const PLAIN: Partial<Record<Release["action"], string>> = { pin: "The versions that ran were recorded as a release." };

/** One release: where it runs, what was said of it, who made it and what it changed. */
export function ReleaseRow({ release, by, ...page }: AppPage & { release: Release; by: string }) {
  const [open, setOpen] = useState(false);
  const { number, action, restored, note, created_at } = release;
  const lines = linesOf(release, page.detail);
  const agent = byAssistant(release);
  return (
    <li className="flex items-start gap-2 py-3">
      <div className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)] gap-1">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1"><h3 className="font-semibold">Release {number}</h3><Tags release={release} /></div>
        {action === "rollback" ? <p>It was rolled back to release {restored}. This release has the same content.</p> : <NoteText note={note || PLAIN[action]} />}
        <p className="text-xs text-muted-foreground"><When at={created_at} className={IN_LINE} />, by {by}{agent && `. ${agent}.`}</p>
        {lines.length === 0
          ? <p className="text-xs text-muted-foreground">{number > 1 ? `No changes since release ${number - 1}` : "No changes"}</p>
          : <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide changes" : plural(lines.length, "change")}</Button>}
        {open && <ChangeList label={`Changes in release ${number}`} lines={lines} few={8} />}
      </div>
      <ActionMenu label={`More actions for release ${number}`} groups={menuOf(page, release)} />
    </li>
  );
}
