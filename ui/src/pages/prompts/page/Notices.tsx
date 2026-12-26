import type { ReactNode } from "react";

import type { PromptDetail, PromptRequest } from "@/api/prompts/types";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { InnerLink } from "@/pages/connections/InnerLink";
import { PersonName } from "../parts/PersonName";
import { titleOf, toPrompt, type Navigate } from "../parts/words";

/** The request of one prompt, open in the list of administrators. */
export const toRequest = (id: string) => `/admin/prompts?show=requests&open=${encodeURIComponent(id)}`;

interface Props {
  prompt: PromptDetail;
  personaOf: (name: string) => string;
  onNavigate: Navigate;
  onTakeBack: () => void;
  onOffer: () => void;
}

const sayWho = (r: PromptRequest, personaOf: Props["personaOf"]) => (r.kind === "everyone" ? "everyone" : (r.personas ?? []).map(personaOf).join(" and "));

const Decide = ({ prompt, onNavigate, children }: { prompt: PromptDetail; onNavigate: Navigate; children: ReactNode }) => (prompt.can.decide ? <InnerLink inText to={toRequest(prompt.id)} go={onNavigate}>{children}</InnerLink> : null);

/** What the reader has to know before running it. */
export function Notices(props: Props) {
  return <><OutOfUse {...props} /><Offered {...props} /><Refused {...props} /><NewText {...props} /></>;
}

function OutOfUse({ prompt: p, onNavigate }: Props) {
  if (p.status === "superseded") {
    return <Note tone="warn" title="This prompt was replaced.">{p.replacement ? <InnerLink inText to={toPrompt(p.replacement.id)} go={onNavigate}>Open “{titleOf(p.replacement)}”</InnerLink> : "You do not have access to the replacement. Contact its owner."}</Note>;
  }
  if (p.status !== "deprecated") return null;
  return <Note tone="warn" title="This prompt is outdated.">{p.library ? "Only its owner and administrators can still run it." : "It can still be run, but is no longer recommended."}</Note>;
}

function Offered({ prompt: p, personaOf, onNavigate, onTakeBack }: Props) {
  const r = p.request;
  if (!r || r.kind === "text") return null;
  return (
    <Note title={<><PersonName email={r.asked_by} start /> requested to make this prompt available to {sayWho(r, personaOf)}.</>}>
      {p.can.take_back && <>The request is waiting for an administrator. <Button type="button" variant="link" size="text" onClick={onTakeBack}>Withdraw request…</Button>{" "}</>}
      <Decide prompt={p} onNavigate={onNavigate}>Review request</Decide>
    </Note>
  );
}

function Refused({ prompt: p, onOffer }: Props) {
  if (!p.refusal || p.request) return null;
  return (
    <Note tone="warn" title={p.mine ? "Your request was declined." : "The request was declined."}>
      <PersonName email={p.refusal.by} start /> replied: “{p.refusal.reason}” {p.can.offer && <Button type="button" variant="link" size="text" onClick={onOffer}>Submit again…</Button>}
    </Note>
  );
}

function NewText({ prompt: p, onNavigate }: Props) {
  if (!p.waiting) return null;
  return <Note title={`Version ${p.waiting.version} is waiting for approval.`}>Until then, version {p.version} is used. <Decide prompt={p} onNavigate={onNavigate}>Review request</Decide></Note>;
}
