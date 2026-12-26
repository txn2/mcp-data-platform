import { useState, type ReactNode } from "react";

import { askToOpen, useOpenToAll, useOpenToAllChanged, type OpenToAll as Stand } from "@/api/automations/approval";
import { useWork } from "@/api/automations/one";
import { useHandlersOf, type OfHandler } from "@/api/automations/of";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { ItemLink, When } from "@/components/ui/values";
import { toast } from "@/lib/toast";
import { sayCount } from "@/lib/values";
import type { One } from "../page/useOne";
import { linkTo } from "../routes";
import { titleOf, whyNot } from "../words";

// People who are not signed in get a version of a form that an administrator
// approved (#3411): where that stands, and asking for it.

const MOST = 2000;

function AskSheet({ one, onClose }: { one: One; onClose: () => void }) {
  const [reason, setReason] = useState("");
  const work = useWork();
  const changed = useOpenToAllChanged(one.id);
  const version = one.row.version;
  const send = () => work.mutate(() => askToOpen(one.id, version, reason.trim()), {
    onSuccess: () => {
      void changed();
      toast({ text: "Your request is sent." });
      onClose();
    },
  });
  return (
    <Sheet
      open
      kind="small"
      onClose={onClose}
      title="Ask to open the form to everyone"
      about={titleOf(one.row)}
      dirty={reason !== ""}
      busy={work.isPending}
      onSubmit={send}
      failure={work.error && <Note tone="error" title="It was not sent">{whyNot(work.error)}</Note>}
      footer={<><Button type="button" variant="outline" disabled={work.isPending} onClick={onClose}>Cancel</Button><Button type="submit" busy={work.isPending && "Sending…"}>Send to the administrators</Button></>}
    >
      <p>An administrator opens version {sayCount(version)} of the form, sees what changed, and approves or declines. You get a message. Until then, only people who are signed in can open it.</p>
      <TextAreaField label="Why should everyone be able to open it?" rows={4} max={MOST} value={reason} onChange={setReason} help="Say who will fill it in, and where they find it. For example: “Customers fill it in on our contact page.”" />
    </Sheet>
  );
}

/** For an administrator: files the request and opens it, where the code and what is new in it are read before the answer. */
function LookAndApprove({ one }: { one: One }) {
  const work = useWork();
  const changed = useOpenToAllChanged(one.id);
  const { version } = one.row;
  const open = () => work.mutate(async () => {
    const request = await askToOpen(one.id, version, "");
    void changed();
    one.go(`/approvals/${encodeURIComponent(request.id)}`);
  }, { onError: (err) => toast({ text: `The request could not be opened. ${whyNot(err)}` }) });
  return <Button type="button" variant="link" className="px-0" busy={work.isPending && "Opening…"} onClick={open}>Look at version {sayCount(version)} and approve it</Button>;
}

interface Props {
  one: One;
  handler: OfHandler;
  /** Opens the settings of the address. */
  onChange: () => void;
}

const OTHERS_GET = (approved: number) => (approved ? `People who are not signed in get version ${sayCount(approved)} until then.` : "Only people who are signed in can open the form until then.");

type Ask = (label: string) => ReactNode;

function Waiting({ of: { approved, waiting }, one: { admin, go } }: { of: Stand; one: One }) {
  const to = `/approvals/${encodeURIComponent(waiting!.id)}`;
  return <Note title={`Version ${sayCount(waiting!.version)} waits for an administrator.`}>Asked <When at={waiting!.created_at} />. {OTHERS_GET(approved)} {admin && <ItemLink name="Open the request" href={linkTo(to)} onOpen={() => go(to)} />}</Note>;
}

/** Everyone may open it, but not yet at its newest version. */
function Behind({ approved, one, ask }: { approved: number; one: One; ask: Ask }) {
  const { version } = one.row;
  return (
    <Note tone="warn" title={`People who are not signed in still get version ${sayCount(approved)}.`}>
      Version {sayCount(version)} is not approved for them yet.{" "}
      {one.admin ? <LookAndApprove one={one} /> : ask(`Ask to approve version ${sayCount(version)}…`)}
    </Note>
  );
}

function Declined({ of: { approved, declined }, version, ask }: { of: Stand; version: number; ask: Ask }) {
  return <Note tone="warn" title={`An administrator declined version ${sayCount(version)}.`}><span className="wrap-anywhere">{declined!.decision_comment}</span>{approved > 0 && ` ${OTHERS_GET(approved).replace(" until then", "")}`} {ask("Ask again…")}</Note>;
}

/** Only people who are signed in may open it. */
function Closed({ approved, admin, onChange, ask }: { approved: number; admin: boolean; onChange: () => void; ask: Ask }) {
  if (approved > 0) return <Note title={`Version ${sayCount(approved)} is approved for everyone.`}>Now only people who are signed in can open the form. <Button type="button" variant="link" className="px-0" onClick={onChange}>Open it to everyone…</Button></Note>;
  return admin ? null : <p className="flex flex-wrap items-center gap-x-2">Only people who are signed in can open it. {ask("Ask to open it to everyone…")}</p>;
}

/** A version is approved that the release of the application does not hold yet. */
function Ahead({ of: { approved, ahead }, served, admin, onChange }: { of: Stand; served: number; admin: boolean; onChange: () => void }) {
  const title = `Version ${sayCount(ahead)} is approved, but no release of the application holds it yet.`;
  if (approved > 0) return <Note title={title}>People who are not signed in get version {sayCount(approved)} until then.</Note>;
  return (
    <Note tone="warn" title={title}>
      Only people who are signed in can open the form until then. They get version {sayCount(served)}.{" "}
      {admin && <Button type="button" variant="link" className="px-0" onClick={onChange}>Open version {sayCount(served)} to everyone…</Button>}
    </Note>
  );
}

/** It is opened to everyone, for example by an import, and nobody approved a version. */
function Shut({ one, served, onChange, ask }: { one: One; served: number; onChange: () => void; ask: Ask }) {
  const { version } = one.row;
  return (
    <Note tone="warn" title="People who are not signed in cannot open the form yet.">
      No version is approved for them.{" "}
      {!one.admin ? ask(`Ask to approve version ${sayCount(version)}…`) : served === version
        ? <LookAndApprove one={one} />
        : <Button type="button" variant="link" className="px-0" onClick={onChange}>Open version {sayCount(served)}, which the application runs, to everyone…</Button>}
    </Note>
  );
}

/** What there is to say, and nothing for a form that is open to all at its newest version. */
function sayStand(of: Stand, { one, handler: h, onChange, served }: Props & { served: number }, ask: Ask): ReactNode {
  const { version } = one.row;
  if (of.waiting) return <Waiting of={of} one={one} />;
  if (of.declined) return <Declined of={of} version={version} ask={ask} />;
  if (h.auth_mode !== "bot_check" && h.auth_mode !== "public") return <Closed approved={of.approved || of.ahead} admin={one.admin} onChange={onChange} ask={ask} />;
  if (of.ahead) return <Ahead of={of} served={served} admin={one.admin} onChange={onChange} />;
  if (of.approved === 0) return <Shut one={one} served={served} onChange={onChange} ask={ask} />;
  return of.approved < version ? <Behind approved={of.approved} one={one} ask={ask} /> : null;
}

/** Whether everyone may open the form, and what waits for that. */
export function OpenToAll(props: Props) {
  const { one } = props;
  const [asking, setAsking] = useState(false);
  const served = useHandlersOf(one.id).data?.endpoint?.runs_version ?? one.row.version;
  const { data } = useOpenToAll(one.id, one.row.version, served);
  if (!data) return null;
  return (
    <>
      {sayStand(data, { ...props, served }, (label) => (one.admin ? null : <Button type="button" variant="link" className="px-0" onClick={() => setAsking(true)}>{label}</Button>))}
      {asking && <AskSheet one={one} onClose={() => setAsking(false)} />}
    </>
  );
}
