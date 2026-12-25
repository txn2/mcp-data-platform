import * as React from "react";
import { Copy, FolderPlus, KeyRound, Link, Trash2 } from "lucide-react";

import { useSecretDetails, type SecretDetails } from "@/api/admin/hooks/secrets";
import { SectionCard } from "@/components/patterns/SectionCard";
import { AddToProjectDialog } from "@/components/projects/AddToProjectDialog";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { DetailPage } from "@/components/ui/detail";
import { copyLink, copyText } from "@/lib/copyLink";
import { usePlaceName } from "@/lib/goBack";
import { inBase } from "@/lib/inApp";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few, withCount } from "@/pages/connections/parts";
import { DeleteSecrets } from "./DeleteSecrets";
import { Destination } from "./Destination";
import { Heed } from "./Heed";
import { Known } from "./Known";
import { NO_KEY, NoKey } from "./NoKey";
import { ChangeSecret, type Change } from "./SecretDoing";
import { endText, KINDS, lastUsedText, LIST, noRequests, pageOf, pathOf, valueAct, wordOf } from "./words";

type Go = (path: string, opts?: { replace?: boolean }) => void;

const isMissing = (error: unknown) => (error as { status?: number } | null)?.status === 404;

/** One secret: whether it works, where it goes and what uses it (#3489). */
export function SecretPage({ name, onNavigate }: { name: string; onNavigate: Go }) {
  const { data, error, refetch } = useSecretDetails(name);
  const [deleted, setDeleted] = React.useState(false);
  usePlaceName(name);
  const frame = { crumbs: [{ label: "Secrets", onOpen: () => onNavigate(LIST) }], name, word: "secret" };
  if (deleted) return <DetailPage {...frame} gone={{ kind: "deleted", by: "Its value is gone." }} />;
  if (!data && isMissing(error)) return <DetailPage {...frame} gone={{ kind: "unknown", why: "Someone deleted it, or the link is wrong." }} />;
  if (!data) return <DetailPage {...frame} load={error ? "failed" : "loading"} onAgain={() => void refetch()} />;
  return <Whole s={data} frame={frame} go={onNavigate} onDeleted={() => setDeleted(true)} />;
}

type Doing = { change: Change } | "delete" | "project" | null;

function Whole({ s, frame, go, onDeleted }: { s: SecretDetails; frame: React.ComponentProps<typeof DetailPage>; go: Go; onDeleted: () => void }) {
  const [doing, setDoing] = React.useState<Doing>(null);
  const change = (what: Change) => () => setDoing({ change: what });
  const close = () => setDoing(null);
  return (
    <>
      <DetailPage
        {...frame}
        status={{ ...wordOf(s), why: whyOf(s) }}
        line={<span className="text-muted-foreground">{endText(s)}</span>}
        actions={
          <>
            <Button type="button" variant={s.waiting ? "default" : "outline"} reason={s.can_store ? undefined : NO_KEY} onClick={change("value")}><KeyRound aria-hidden />{valueAct(s)}…</Button>
            <ActionMenu
              label="More for this secret"
              groups={[[
                ...(noRequests(s) ? [] : [{ id: "copy", label: "Copy the text for requests", icon: Copy, onSelect: () => copyText(s.placeholder, "The text for requests") }]),
                { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(pageOf(s.name))) },
                { id: "project", label: "Add to a project…", icon: FolderPlus, onSelect: () => setDoing("project") },
              ]]}
              destructive={[{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => setDoing("delete") }]}
            />
          </>
        }
        notice={!s.can_store && <NoKey />}
        about={<><Heed s={s} /><About s={s} onChange={change("description")} /></>}
        facts={<Known s={s} go={go} />}
        mainFact={lastUsedText(s)}
      >
        <SectionCard title={withCount("Where it may be sent", s.sent_to.length)} action={<ChangeButton what="where it may be sent" onClick={change("destinations")} />}>
          <p className="text-muted-foreground">A request through any other connection is refused.</p>
          <Few items={s.sent_to} few={6} label="Where it may be sent" idOf={(to) => to.name}>{(to) => <Destination to={to} go={go} />}</Few>
        </SectionCard>
        <SectionCard title="Who can use it" action={!s.cannot_be_limited && <ChangeButton what="who can use it" onClick={change("who")} />}><Who s={s} /></SectionCard>
        <UsedBy s={s} go={go} />
      </DetailPage>
      {doing === "delete" && <DeleteSecrets rows={[s]} uses={s.uses} onClose={close} onDone={() => { close(); onDeleted(); }} />}
      {doing === "project" && <AddToProjectDialog kind="secret" items={[{ id: s.name, name: s.name }]} onClose={close} onNavigate={go} />}
      {doing && typeof doing === "object" && <ChangeSecret name={s.name} change={doing.change} onClose={close} />}
    </>
  );
}

const ChangeButton = ({ what, onClick }: { what: string; onClick: () => void }) => <Button type="button" variant="link" className="px-1" aria-label={`Change ${what}`} onClick={onClick}>Change</Button>;

function whyOf(s: SecretDetails) {
  if (s.state === "waiting") return s.used_by.total ? "nobody has entered its value" : "nothing uses it yet";
  return undefined;
}

function About({ s, onChange }: { s: SecretDetails; onChange: () => void }) {
  const [all, setAll] = React.useState(false);
  const long = s.description.length > 280;
  return (
    <div className="max-w-205">
      <p className="wrap-anywhere whitespace-pre-line">{s.description ? (long && !all ? `${s.description.slice(0, 270).trimEnd()}…` : s.description) : <span className="text-muted-foreground">Nobody wrote what it is.</span>}</p>
      <div className="flex flex-wrap gap-x-3">
        {long && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all of it"}</Button>}
        <Button type="button" variant="link" className="-ml-1 px-1" onClick={onChange}>{s.description ? "Change the description" : "Say what it is"}</Button>
      </div>
    </div>
  );
}

function Who({ s }: { s: SecretDetails }) {
  const one = s.allow_connections.length === 1 ? "the connection" : "one of the connections";
  return (
    <>
      {s.cannot_be_limited && <p>{s.allow_connections.length > 1 ? `Everyone who can use ${one}, and the portal` : "The portal"}, for every visitor of an endpoint. It cannot be limited to some personas.</p>}
      {!s.cannot_be_limited && (s.persona_names.length ? <p>Only <b>{s.persona_names.join(", ")}</b>, and administrators.</p> : <p>{noRequests(s) ? "Every automation." : `Everyone who can use ${one}.`}</p>)}
      <p className="text-muted-foreground">{noRequests(s) ? "Nobody can read the value." : "They use it by its name. Nobody can read the value."}</p>
    </>
  );
}

function UsedBy({ s, go }: { s: SecretDetails; go: Go }) {
  return (
    <SectionCard title={withCount("Used by", s.uses.length)}>
      {s.uses.length === 0 && <p>Nothing that the portal knows of.{!noRequests(s) && " An assistant can still use it by its name."}</p>}
      <Few items={s.uses} few={6} label="Used by" idOf={(u) => `${u.kind}/${u.id}/${u.name}`}>
        {(u) => (
          <li className="border-b py-1.5 last:border-b-0">
            {u.href ? <InnerLink to={pathOf(u.href)} go={go} className="font-medium">{u.name}</InnerLink> : <span className="font-medium wrap-anywhere">{u.name}</span>}
            <span className="block text-muted-foreground">{KINDS[u.kind]}</span>
          </li>
        )}
      </Few>
    </SectionCard>
  );
}
