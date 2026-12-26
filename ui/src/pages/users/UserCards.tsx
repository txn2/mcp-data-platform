import { Mail, Trash2 } from "lucide-react";

import type { HeldPersona, UserAddress, UserPage, UserRole } from "@/api/admin/hooks/users";
import { useNames } from "@/api/portal/hooks/names";
import { SectionCard } from "@/components/patterns/SectionCard";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { callsByPerson, listed, nameOf, personaPage } from "@/lib/peopleWords";
import { sayAddress } from "@/lib/person";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few, withCount } from "@/pages/connections/parts";
import type { UserDoing } from "./UserDoing";
import { callOf, isExternal } from "./words";

interface CardProps {
  user: UserPage;
  go: (path: string) => void;
  onDo: (doing: UserDoing) => void;
}

type Says = (by: string | undefined, at: string | undefined) => string;

/** "Lisa Chang, 12 days ago" */
function useSays(emails: (string | undefined)[]): Says {
  const names = useNames(emails);
  return (by, at) => [by && (names[by.toLowerCase()] ?? by), at && sayWhen(new Date(at))].filter(Boolean).join(", ");
}

const Item = ({ children, action }: { children: React.ReactNode; action?: React.ReactNode }) => (
  <li className="flex items-start gap-2 border-b py-1.5 last:border-b-0"><div className="min-w-0 flex-1 wrap-anywhere">{children}</div>{action}</li>
);
const Soft = ({ children }: { children: React.ReactNode }) => <span className="block text-muted-foreground">{children}</span>;
const Remove = ({ what, onClick }: { what: string; onClick: () => void }) => <Button type="button" variant="link" className="shrink-0 px-1" aria-label={`Remove ${what}`} onClick={onClick}>Remove</Button>;
const Add = ({ label, onClick }: { label: string; onClick: () => void }) => <Button type="button" variant="link" className="px-1 max-md:min-w-11" aria-label={label} onClick={onClick}>Add</Button>;

/** Why somebody has no persona, and what to do. */
function noneText(u: UserPage): string {
  if (u.not_counted.some((n) => n.why !== "deleted")) return "";
  if (!u.last_sign_in) return "None yet. Roles are available after the first sign-in.";
  if (u.roles.length === 0) return "None. The sign-in system sent no roles.";
  return `None. ${u.roles.length === 1 ? `The role ${u.roles[0]} assigns` : "Their roles assign"} no persona, so this user cannot open the portal. Add a persona here, or add one of the roles to a persona.`;
}

/** The personas that somebody has, and what gives each one. */
export function PersonasCard({ user, go, onDo }: CardProps) {
  const says = useSays([...user.personas.map((p) => p.added_by), ...user.not_counted.map((n) => n.assigned_by)]);
  const external = isExternal(user);
  const none = user.personas.length === 0 && !user.no_access ? noneText(user) : "";
  const add = <Add label="Add personas" onClick={() => onDo({ what: "personas" })} />;
  return (
    <SectionCard title={withCount("Personas", user.personas.length + user.not_counted.length)} action={!external && add}>
      <div className="grid gap-2">
        {user.no_access && <p className="text-muted-foreground">No personas are in effect while access is blocked. They apply again when you restore access.</p>}
        {none && <p>{none}</p>}
        <Few items={user.personas} few={6} label="Personas" idOf={(p) => p.name}>{(p) => <Persona p={p} off={Boolean(user.no_access)} says={says} go={go} onDo={onDo} />}</Few>
        <Few items={user.not_counted} few={6} label="Personas not in effect" idOf={(p) => p.persona}>
          {(p) => (
            <Item action={<Remove what={`the persona ${p.display_name}`} onClick={() => onDo({ what: "remove-persona", persona: { name: p.persona, display_name: p.display_name }, counts: false, roles: [] })} />}>
              <span className="font-medium">{p.display_name}</span>
              <Soft>Added by {says(p.assigned_by, p.assigned_at)}</Soft>
              {p.why === "deleted" && <Soft>This persona was deleted</Soft>}
              <Status word="Not in effect" tone="off" />
            </Item>
          )}
        </Few>
        <WhyNot user={user} />
        {user.personas.length > 1 && !user.no_access && <p className="text-muted-foreground">Permissions of all personas are combined. A tool and its connection must be allowed by the same persona.</p>}
      </div>
    </SectionCard>
  );
}

function WhyNot({ user }: { user: UserPage }) {
  const why = (reason: UserPage["not_counted"][number]["why"]) => user.not_counted.some((n) => n.why === reason);
  if (why("external") && isExternal(user)) return <Note tone="warn" title={`“${user.personas[0]!.display_name}” is for external people, who can have only that persona.`}>Personas added here are not in effect.</Note>;
  if (!why("not_confirmed")) return null;
  return <Note tone="warn" title="The sign-in system has not confirmed this email address.">Personas added here take effect at the next sign-in after the address is confirmed.</Note>;
}

function Persona({ p, off, says, go, onDo }: { p: HeldPersona; /** They have No access, so it counts again later. */ off: boolean; says: Says } & Pick<CardProps, "go" | "onDo">) {
  return (
    <Item action={p.by_hand && <Remove what={`the persona ${p.display_name}`} onClick={() => onDo({ what: "remove-persona", persona: p, counts: true, roles: p.roles })} />}>
      <InnerLink to={personaPage(p.name)} go={go} className="font-medium">{p.display_name}</InnerLink>
      {p.external && <Soft>For external people</Soft>}
      {p.roles.length > 0 && <Soft>Assigned by the {p.roles.length === 1 ? "role" : "roles"} {listed(p.roles)}</Soft>}
      {p.by_hand && <Soft>{p.roles.length ? "Also added" : "Added"} by {says(p.added_by, p.added_at)}</Soft>}
      {off && <Status word="Not in effect" tone="off" />}
    </Item>
  );
}

/** "Gives “Finance”. Lets them run 2 automations" */
export function sayRole(r: UserRole): string {
  const gives = listed(r.gives.map((p) => `“${p.display_name}”`));
  const persona = r.first ? `Would assign ${gives}, but “${r.first.display_name}” has a higher priority` : `Assigns ${gives}`;
  return [gives ? persona : "Assigns no persona", r.automations > 0 && `Access to run ${plural(r.automations, "automation")}`].filter(Boolean).join(". ");
}

export function RolesCard({ user, onDo }: Pick<CardProps, "user" | "onDo">) {
  const says = useSays(user.here_roles.map((r) => r.added_by));
  return (
    <SectionCard title={withCount("Roles", user.here_roles.length + user.sign_in_roles.length)} action={<Add label="Add a role" onClick={() => onDo({ what: "role" })} />}>
      <div className="grid gap-2">
        <p className="text-muted-foreground">A role can assign a persona or give access to an automation.</p>
        {user.here_roles.length > 0 && <h3 className="font-medium">Added here</h3>}
        <Few items={user.here_roles} few={6} label="Added in the portal" idOf={(r) => r.role}>
          {(r) => (
            <Item action={<Remove what={`the role ${r.role}`} onClick={() => onDo({ what: "remove-role", role: r.role })} />}>
              <span className="font-medium">{r.role}</span>
              <Soft>{sayRole(r)}</Soft>
              <Soft>Added by {says(r.added_by, r.added_at)}</Soft>
              {user.addresses.some((a) => a.first && a.not_confirmed) && <Status word="Not in effect yet" tone="off" />}
            </Item>
          )}
        </Few>
        <h3 className="font-medium">From the sign-in system</h3>
        <Few items={user.sign_in_roles} few={5} label="Roles from the sign-in system" idOf={(r) => r.role}>{(r) => <Item><span className="font-medium">{r.role}</span><Soft>{sayRole(r)}</Soft></Item>}</Few>
        <p className="text-muted-foreground">{fromThere(user)}</p>
      </div>
    </SectionCard>
  );
}

function fromThere(user: UserPage) {
  if (user.sign_in_roles.length > 0) return "Change these roles in the sign-in system. Changes apply at the next sign-in.";
  return user.last_sign_in ? "None at the last sign-in." : "Available after the first sign-in.";
}

export function AddressesCard({ user, onDo }: Pick<CardProps, "user" | "onDo">) {
  const says = useSays(user.addresses.map((a) => a.added_by));
  const who = callOf(user) || "this user";
  return (
    <SectionCard title={withCount("Email addresses", user.addresses.length)} action={<Add label="Add an email address" onClick={() => onDo({ what: "address" })} />}>
      <div className="grid gap-2">
        <p className="text-muted-foreground">Anyone who signs in with one of these addresses is signed in as {who}, if the sign-in system confirms the address.</p>
        <Few items={user.addresses} few={6} label="Email addresses" idOf={(a) => a.address}>{(a) => <Address a={a} says={says} onDo={onDo} />}</Few>
        <p className="text-muted-foreground">{user.messages_chosen ? `Messages go to ${user.messages_to}, as chosen by ${callOf(user) || nameOf(user)} in Settings.` : "Messages go to the main address."}</p>
      </div>
    </SectionCard>
  );
}

function lastOf(a: UserAddress) {
  if (a.last_sign_in) return `Last sign-in ${sayWhen(new Date(a.last_sign_in))}`;
  return "Not used to sign in yet";
}

function Address({ a, says, onDo }: { a: UserAddress; says: Says; onDo: CardProps["onDo"] }) {
  const menu = (
    <ActionMenu
      label={`More actions for ${a.address}`}
      groups={[[{ id: "main", label: "Set as main address…", icon: Mail, onSelect: () => onDo({ what: "main", address: a.address }) }]]}
      destructive={[{ id: "remove", label: "Remove…", icon: Trash2, reason: a.first ? "This address was used for the first sign-in" : undefined, onSelect: () => onDo({ what: "remove-address", address: a.address }) }]}
    />
  );
  return (
    <Item action={!a.main && menu}>
      <span className="font-medium">{sayAddress(a.address)}</span>
      {a.main && <Soft>Main address, shown in the portal</Soft>}
      {a.added_by && <Soft>Added by {says(a.added_by, a.added_at)}</Soft>}
      <Soft>{lastOf(a)}</Soft>
      {a.not_confirmed && <Status word="Not confirmed" tone="warn" />}
    </Item>
  );
}

const Counted = ({ label, children }: { label: string; children: React.ReactNode }) => <div className="flex items-baseline justify-between gap-3 border-b py-1.5 last:border-b-0"><dt className="text-muted-foreground">{label}</dt><dd className="text-right">{children}</dd></div>;

/** Why somebody can use nothing. */
export function nothingText(u: Pick<UserPage, "access">): string {
  switch (u.access) {
    case "no_access": return "No permissions while access is blocked.";
    case "not_confirmed": return "None yet. Personas added here take effect when the sign-in system confirms the email address.";
    case "not_signed_in": return "None yet. Personas are assigned at the first sign-in.";
    default: return "None, because this user has no persona.";
  }
}

export function UseCard({ user, onOpen }: { user: UserPage; onOpen: () => void }) {
  return (
    <SectionCard title="Permissions">
      {user.no_access || user.personas.length === 0 ? <p>{nothingText(user)}</p> : (
        <div className="grid justify-items-start gap-2">
          <dl className="w-full">
            <Counted label="Tools">{sayCount(user.tools.can)} of {sayCount(user.tools.of)}</Counted>
            <Counted label="Connections">{sayCount(user.connections.can)} of {sayCount(user.connections.of)}</Counted>
            <Counted label="Administration">{user.administrator ? "Yes" : "No"}</Counted>
          </dl>
          {!user.last_sign_in && <p className="text-muted-foreground">These permissions apply from the first sign-in, if the sign-in system confirms the email address. Roles can add more.</p>}
          <Button type="button" variant="link" className="-ml-1 px-1" onClick={onOpen}>Check a permission</Button>
        </div>
      )}
    </SectionCard>
  );
}

const only = (path: string, filter: string, email: string) => `${path}?${new URLSearchParams({ [`f.${filter}`]: email })}`;

export function OwnsCard({ user, go }: Pick<CardProps, "user" | "go">) {
  const { assets, automations, api_keys: keys, calls_7d: calls } = user.owns;
  const lines: [string, number, string][] = [
    ["Assets", assets, only("/admin/assets", "owner", user.email)],
    ["Automations", automations, only("/admin/automations", "owner", user.email)],
    ["Keys", keys, `/admin/keys?${new URLSearchParams({ q: user.email })}`],
    ["Calls in the last 7 days", calls, callsByPerson(user.email)],
  ];
  if (lines.every(([, n]) => n === 0)) return <SectionCard title="Items and activity"><p>No items, and no calls in the last 7 days.</p></SectionCard>;
  return (
    <SectionCard title="Items and activity">
      <dl>{lines.map(([label, n, to]) => <Counted key={label} label={label}>{n > 0 ? <InnerLink to={to} go={go}>{sayCount(n)}<span className="sr-only"> of {nameOf(user)}, open them</span></InnerLink> : "None"}</Counted>)}</dl>
    </SectionCard>
  );
}
