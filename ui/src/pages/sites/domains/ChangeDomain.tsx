import { useState, type ReactNode } from "react";

import { useSiteDone } from "@/api/sites/base";
import { useChangeDomain, useMoveDomain, useRemoveDomain, type OwnDomain } from "@/api/sites/domains";
import { environmentOf, type Site } from "@/api/sites/site";
import { ListField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { AskSheet } from "@/pages/projects/frame/AskSheet";
import { sayCount } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { FormSheet } from "../FormSheet";
import { wordsOf } from "../words";
import { redirecting } from "./domainWords";

// The windows that change a domain people may be using now. Each says first
// what visitors will notice.

export type DomainAsk = "main" | "redirect" | "private" | "public" | "move" | "remove";

interface Props {
  site: Site;
  domain: OwnDomain;
  all: OwnDomain[];
  onClose: () => void;
}

export function ChangeDomain({ what, ...props }: Props & { what: DomainAsk }) {
  if (what === "public") return <MakePublic {...props} />;
  if (what === "move") return <Move {...props} />;
  return what === "remove" ? <Remove {...props} /> : <Change what={what} {...props} />;
}

const mainOf = ({ domain: d, all }: Props) => all.find((x) => x.primary && x.environment === d.environment && x !== d);
/** The domains whose visitors come to this one. */
const leading = (d: OwnDomain | undefined, all: OwnDomain[]) => (d?.primary ? all.filter((x) => x.mode === "redirect" && x.environment === d.environment).map((x) => x.hostname) : []);

interface Question {
  title: string;
  act: string;
  acting: string;
  no?: string;
  danger?: boolean;
  fault: string;
  done: string;
  change: { public?: boolean; primary?: boolean; mode?: "serve" | "redirect" };
  says: (p: Props) => ReactNode;
}

function NewMain(p: Props) {
  const { domain: d, all } = p;
  const main = mainOf(p);
  const lead = leading(main, all).filter((h) => h !== d.hostname);
  return (
    <>
      <p>{main ? `${main.hostname} still opens the website.` : `Other domains of ${d.environment} can then redirect to this domain.`}{lead.length > 0 && ` ${redirecting(lead)} to the new main domain then.`}</p>
      {!d.state.works && <p><b className="font-semibold">This domain does not work yet.</b> Visitors who are redirected to it see an error until the setup is finished.</p>}
    </>
  );
}

function Redirected(p: Props) {
  const main = mainOf(p);
  return (
    <>
      <p>Visitors then go to {main?.hostname ?? "the main domain"}. A link to a page still opens that page.</p>
      {main && !main.state.works && <p><b className="font-semibold">{main.hostname} does not work yet.</b> Visitors see an error until its setup is finished.</p>}
      <p>Browsers remember a redirect. If you change this later, some visitors are still redirected for a while.</p>
    </>
  );
}

function SignIn({ site, domain: d, all }: Props) {
  const lead = leading(d, all);
  const gated = environmentOf(site, d.environment)?.requires_approval;
  return (
    <>
      <p>Visitors without access can then no longer open the website at this domain{lead.length > 0 && `, or at ${lead.length > 3 ? `the ${lead.length} domains that redirect to it` : lead.join(", ")}`}. People with access can open it after signing in.</p>
      <p>Only the owner or an administrator can make it public again.{gated && " That needs an approval."}</p>
    </>
  );
}

const QUESTIONS: Record<"main" | "redirect" | "private", (host: string) => Question> = {
  main: (h) => ({ title: `Make ${h} the main domain?`, act: "Make it the main domain", acting: "Changing…", fault: "The main domain was not changed", done: `${h} is the main domain`, change: { primary: true }, says: NewMain }),
  redirect: (h) => ({ title: `Redirect ${h}?`, act: "Redirect", acting: "Changing…", fault: "The domain does not redirect", done: `${h} redirects now`, change: { mode: "redirect" }, says: Redirected }),
  private: (h) => ({ title: `Require sign-in at ${h}?`, act: "Require sign-in", acting: "Closing…", no: "Keep it public", danger: true, fault: "The domain is still public", done: `People must sign in at ${h}`, change: { public: false }, says: SignIn }),
};

function Change({ what, ...props }: Props & { what: "main" | "redirect" | "private" }) {
  const { site, domain: d, onClose } = props;
  const change = useChangeDomain(site.name);
  const done = useSiteDone(site.name);
  const q = QUESTIONS[what](d.hostname);
  const Says = q.says;
  return (
    <AskSheet title={q.title} act={q.act} no={q.no} danger={q.danger} busy={change.isPending && q.acting} failure={change.error && `${q.fault}. ${wordsOf(change.error)}`} onClose={onClose} onAct={() => change.mutate({ host: d.hostname, ...q.change }, { onSuccess: ({ undo }) => { onClose(); done(q.done, undo); } })}>
      <Says {...props} />
    </AskSheet>
  );
}

/** Nobody types a name that long to confirm it. */
const LONG = 60;

/** Typing the domain, before anyone on the internet can open it. */
function Confirm({ host, value, onChange }: { host: string; value: string; onChange: (typed: string) => void }) {
  const long = host.length > LONG;
  const word = long ? "public" : host;
  return <TextField label={long ? "Type “public” to confirm" : "Type the domain to confirm"} required example={word} missing={`Type ${word}.`} value={value} onChange={onChange} check={(v) => (v.trim().toLowerCase() === word ? "" : `This is not the same. Type ${word}.`)} />;
}

interface PublicWords { act: string; acting: string; who: string; until: string }
const NOW: PublicWords = { act: "Make public", acting: "Opening…", who: "Anyone on the internet can then", until: "" };
const LATER: PublicWords = { act: "Ask for approval", acting: "Asking…", who: "After the approval, anyone on the internet can", until: " Until then, people must sign in." };

function MakePublic({ site, domain: d, all, onClose }: Props) {
  const [typed, setTyped] = useState("");
  const admin = useAuthStore((s) => s.user?.is_admin ?? false);
  const change = useChangeDomain(site.name);
  const done = useSiteDone(site.name);
  const asks = !admin && environmentOf(site, d.environment)?.requires_approval === true;
  const words = asks ? LATER : NOW;
  const send = () => change.mutate({ host: d.hostname, public: true, reason: asks ? typed.trim() : undefined }, {
    onSuccess: (a) => {
      onClose();
      // The server says whether it was done or asked for: a rule may have changed since the page was read.
      done(a.status === "awaiting_approval" ? "The request is sent for approval" : `${d.hostname} is public`, a.undo);
    },
  });
  return (
    <FormSheet title={`Make ${d.hostname} public?`} act={words.act} acting={words.acting} fault="The domain is not public" danger={!asks} dirty={typed !== ""} busy={change.isPending} error={change.error} onSubmit={send} onClose={onClose}>
      <p>
        <b className="font-semibold">{words.who} open {d.environment} at this domain, without signing in.</b> This includes every later release of {d.environment}.
        {leading(d, all).length > 0 && " Domains that redirect here are public too."}{words.until}
      </p>
      {asks
        ? <TextAreaField label="Reason" required missing="Write a reason for the person who approves." max={1000} value={typed} onChange={setTyped} />
        : <Confirm host={d.hostname} value={typed} onChange={setTyped} />}
    </FormSheet>
  );
}

function Move({ site, domain: d, onClose }: Props) {
  const places = site.environments.slice(1).filter((e) => e.name !== d.environment);
  const [to, setTo] = useState(places[0]!.name);
  const move = useMoveDomain(site.name);
  const done = useSiteDone(site.name);
  const next = environmentOf(site, to);
  return (
    <FormSheet title={`Move ${d.hostname}`} act="Move domain" acting="Moving…" fault="The domain was not moved" dirty={false} busy={move.isPending} error={move.error} onSubmit={() => move.mutate({ host: d.hostname, environment: to }, { onSuccess: ({ undo }) => { onClose(); done(`${d.hostname} opens ${to} now`, undo); } })} onClose={onClose}>
      <ListField label="Environment to open" required value={to} onChange={setTo} options={places.map((e) => ({ value: e.name, label: e.name }))} />
      <Note tone={d.public || !next?.release ? "warn" : "plain"} title={next?.release ? undefined : `${to} has no release yet. Visitors see a page that says so.`}>
        {next?.release ? `Visitors of this domain see release ${sayCount(next.release)} at once.` : null}
        {d.public && <> <b className="font-semibold">The domain stays public,</b> so anyone can open {to} there.</>}
      </Note>
    </FormSheet>
  );
}

function Remove({ site, domain: d, all, onClose }: Props) {
  const remove = useRemoveDomain(site.name);
  const done = useSiteDone(site.name);
  return (
    <AskSheet title={`Remove ${d.hostname}?`} act="Remove domain" no="Keep it" danger busy={remove.isPending && "Removing…"} failure={remove.error && `The domain was not removed. ${wordsOf(remove.error)}`} onClose={onClose} onAct={() => remove.mutate(d.hostname, { onSuccess: ({ undo }) => { onClose(); done(`${d.hostname} is removed`, undo); } })}>
      <RemoveWords lead={leading(d, all)} />
    </AskSheet>
  );
}

/** What visitors lose with a domain, and what is left to do at the provider. */
export function RemoveWords({ lead, application = false }: { lead: string[]; application?: boolean }) {
  return (
    <>
      <p>{application ? "The application no longer answers at this domain. The application itself is not changed." : "Visitors can no longer open the website at this domain. The website and its releases are not changed."}</p>
      {lead.length > 0 && <p>{redirecting(lead)} to this domain today, and will then open the website directly.</p>}
      <p>Remove the DNS record too, so that the domain does not point here any more.</p>
    </>
  );
}
