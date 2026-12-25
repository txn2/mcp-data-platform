import type { GivenBy, PersonaPage } from "@/api/admin/hooks/personaPages";
import { useName } from "@/api/portal/hooks/names";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { CopyId, Gap, When } from "@/components/ui/values";
import { cn } from "@/lib/utils";
import { listed, quoted } from "@/lib/peopleWords";
import { plural, sayCount } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few, withCount } from "@/pages/connections/parts";
import { portalText } from "./portalWords";
import { FOR, ofN, referencesOf, SET_IN, SETTINGS } from "./words";

export type OverviewForm = "about" | "roles" | "order";

interface CardProps {
  p: PersonaPage;
  onDo: (form: OverviewForm) => void;
}

const Change = ({ what, onClick }: { what: string; onClick: () => void }) => <Button type="button" variant="link" className="px-1 max-md:min-w-11" aria-label={`Change ${what}`} onClick={onClick}>Change</Button>;
const Item = ({ children }: { children: React.ReactNode }) => <li className="border-b py-1.5 wrap-anywhere last:border-b-0">{children}</li>;
const Soft = ({ children }: { children: React.ReactNode }) => <span className="block text-muted-foreground">{children}</span>;
const Row = ({ label, children }: { label: string; children: React.ReactNode }) => <div className="grid gap-x-4 border-b py-1.5 last:border-b-0 sm:grid-cols-[8.5rem_minmax(0,1fr)]"><dt className="text-muted-foreground">{label}</dt><dd className="wrap-anywhere">{children}</dd></div>;

/** What a persona is, who has it and what they can use, each with its own way to change it (#3480). */
export function Overview({ p, go, onTab, onDo }: CardProps & { go: (path: string) => void; onTab: (tab: string) => void }) {
  const column = "grid grid-cols-[minmax(0,1fr)] gap-3.5";
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3.5 lg:grid-cols-2">
      <div className={column}>
        <About p={p} onDo={onDo} />
        <Roles p={p} onDo={onDo} />
        {p.mapped.length > 0 && <Mapped p={p} />}
        {p.for !== "program" && <Order p={p} onDo={onDo} go={go} />}
      </div>
      <div className={column}>
        <CanUse p={p} onTab={onTab} />
        <AlsoNamed p={p} go={go} />
      </div>
    </div>
  );
}

function About({ p, onDo }: CardProps) {
  const by = useName(p.changed_by) ?? p.changed_by;
  return (
    <SectionCard title="About" action={p.editable && <Change what="the name, description and for whom it is" onClick={() => onDo("about")} />}>
      <dl>
        <Row label="Description">{p.description || <Gap kind="none" />}</Row>
        <Row label="For">{FOR[p.for].label}<Soft>{FOR[p.for].help}</Soft></Row>
        <Row label="Short name"><CopyId id={p.name} what="the short name" whole /></Row>
        <Row label="Set in">{p.set_in === "both" ? "The portal. The configuration file has it too" : SET_IN[p.set_in]}</Row>
        <Row label="Changed">{p.changed_at ? <><When at={p.changed_at} />{by && ` by ${by}`}</> : <Gap kind="unknown" />}</Row>
      </dl>
    </SectionCard>
  );
}

function noRoles(p: PersonaPage): string {
  if (p.for === "program") return "None, so no API key has it. A key gets its persona by a role too.";
  if (p.for !== "external") return "No role gives it. Only people who are added by hand have it.";
  if (p.by_hand === 0) return "No role gives it, so nobody can get it.";
  return `No role gives it. Only the ${plural(p.by_hand, "person", "people")} who ${p.by_hand === 1 ? "was" : "were"} added by hand ${p.by_hand === 1 ? "has" : "have"} it.`;
}

function Roles({ p, onDo }: CardProps) {
  return (
    <SectionCard title={withCount("Roles that give it", p.given_by.length)} action={p.editable && <Change what="the roles that give it" onClick={() => onDo("roles")} />}>
      <div className="grid gap-2">
        {p.given_by.length > 0 ? <p className="text-muted-foreground">From your sign-in system, or given to a person here in the portal.</p> : <p>{noRoles(p)}</p>}
        <Few items={p.given_by} few={5} label="Roles that give it" idOf={(r) => r.role}>{(r) => <Role r={r} p={p} />}</Few>
      </div>
    </SectionCard>
  );
}

function whoHas(r: GivenBy): string {
  if (!r.seen) return "Nobody has signed in with it yet. Check the spelling.";
  if (r.people === 0) return "Nobody has it now";
  const have = `${plural(r.people, "person has", "people have")} it`;
  if (r.other_first === 0) return have;
  return `${have}. For ${r.other_first === r.people ? (r.people === 1 ? "them" : "all of them") : `${sayCount(r.other_first)} of them`} another persona comes first`;
}

function Role({ r, p }: { r: GivenBy; p: PersonaPage }) {
  const others = r.gives.filter((g) => g.name !== p.name);
  return (
    <Item>
      <span className="font-medium">{r.role}</span>
      <Soft>{whoHas(r)}</Soft>
      {others.length > 0 && <Soft>It also gives {listed(others.map((g) => quoted(g.display_name)))}. {p.combined ? "These people have both, unless one of them is for external people." : "These people get the one that comes first in the order. They can read the folder and the prompts of both."}</Soft>}
    </Item>
  );
}

function Mapped({ p }: { p: PersonaPage }) {
  return (
    <SectionCard title="Roles from the configuration file">
      <Few items={p.mapped} few={5} label="Roles from the configuration file" idOf={(r) => r.role}>{(r) => <Item><span className="font-medium">{r.role}</span><Soft>{r.people > 0 ? `${plural(r.people, "person has", "people have")} it` : "Nobody has it now"}</Soft></Item>}</Few>
      <p className="mt-2 text-muted-foreground">The file says that these roles give this persona. They count before the order. They can only be changed in the file.</p>
    </SectionCard>
  );
}

function whatOrderDoes(p: PersonaPage): string {
  if (p.for === "external") return "Someone whose roles give several personas gets the first of them. If they have another one because someone added them, only this external one counts.";
  if (p.combined) return "People get all personas that their roles give. The order says whose text assistants read first.";
  return "Someone whose roles give several personas gets the first of them. Those they were added to by hand come on top.";
}

function Order({ p, onDo, go }: CardProps & { go: (path: string) => void }) {
  const { position, of } = p.rank;
  const at = p.order.findIndex((o) => o.name === p.name);
  const from = Math.max(0, Math.min(at - 1, p.order.length - 3));
  return (
    <SectionCard title="Order" action={p.editable && of > 1 && <Change what="the order" onClick={() => onDo("order")} />}>
      <div className="grid justify-items-start gap-2">
        <p>{whatOrderDoes(p)}</p>
        <ol className="w-full" start={position - at + from}>
          {p.order.slice(from, from + 3).map((o, i) => (
            <li key={o.name} aria-current={o.name === p.name || undefined} className="flex gap-2.5 border-b py-1.5 last:border-b-0">
              <span className="text-muted-foreground tabular-nums">{position - at + from + i}</span>
              <span className={cn("min-w-0 wrap-anywhere", o.name === p.name && "font-semibold")}>{o.display_name}</span>
            </li>
          ))}
        </ol>
        <p className="text-muted-foreground">{position} of {of}</p>
        <InnerLink to={SETTINGS} go={go}>See the whole order in Settings</InnerLink>
      </div>
    </SectionCard>
  );
}

function CanUse({ p, onTab }: { p: PersonaPage; onTab: (tab: string) => void }) {
  const Show = ({ tab, what }: { tab: string; what: string }) => <Button type="button" variant="link" size="text" aria-label={`Show ${what}`} onClick={() => onTab(tab)}>Show</Button>;
  const { use } = p;
  return (
    <SectionCard title="What they can use">
      <div className="grid gap-2">
        <dl>
          {p.for !== "external" && (
            <>
              <Row label="Tools"><span className="flex justify-between gap-2">{ofN(use.tools, use.tools_total)}<Show tab="tools" what="the tools and connections" /></span></Row>
              <Row label="Connections">{ofN(use.connections, use.connections_total)}</Row>
            </>
          )}
          <Row label="Portal"><span className="flex justify-between gap-2">{portalText(p)}<Show tab="portal" what="what they can open in the portal" /></span></Row>
          <Row label="Can share what they own">{p.persona.allow_sharing === false ? "No" : "Yes"}</Row>
          <Row label="Can message people">{p.persona.message_people ? "Yes" : "No"}</Row>
        </dl>
        {p.for !== "external" && use.tools > 0 && use.connections === 0 && <Note tone="warn" title="It has tools, but no connection.">Its assistants cannot reach any data.</Note>}
      </div>
    </SectionCard>
  );
}

function AlsoNamed({ p, go }: { p: PersonaPage; go: (path: string) => void }) {
  const lines = referencesOf(p.references);
  return (
    <SectionCard title="Also named in">
      {lines.length === 0 && <p className="text-muted-foreground">Nothing else names this persona.</p>}
      <Few items={lines} few={8} label="Also named in" idOf={(l) => l.id}>
        {(l) => <Item>{l.text}{l.names && <Soft>{l.names}</Soft>}{l.to && <InnerLink to={l.to} go={go} className="block w-fit">{`Open ${l.place}`}</InnerLink>}</Item>}
      </Few>
    </SectionCard>
  );
}
