import { useState } from "react";
import { useMutation } from "@tanstack/react-query";

import { useSiteDone } from "@/api/sites/base";
import { removeEnvironment, setMainEnvironment, useChangeEnvironment, waits, type EnvironmentChange, type EnvironmentChanged } from "@/api/sites/environments";
import { DEV, environmentOf, statusOf, type Site, type SiteEnvironment } from "@/api/sites/site";
import { CheckField, ListField, RadioField } from "@/components/ui/choice-field";
import { DateTimeField } from "@/components/ui/date-field";
import { Note } from "@/components/ui/say";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { homeZone, momentOf } from "@/lib/fieldTime";
import { plural, sayCount } from "@/lib/values";
import { AskSheet } from "@/pages/projects/frame/AskSheet";
import { useAuthStore } from "@/stores/auth";
import { FormSheet } from "../FormSheet";
import type { DialogProps } from "../frame/dialogs";
import { bareAddress, quoted } from "../words";
import { addressFor, mainAddress, nameProblem, orderWith, placesFor, slugOf, versionOf } from "./names";
import { SAY_OFFLINE, sayBack } from "./words";

// What is done with one environment (#3380, #3381): taking it offline, sending
// its visitors elsewhere, its name, its place, and removing it.

/** Sends one change of an environment, and closes when it is done. */
function useSend({ site, facts, asked, onClose }: DialogProps, fresh = false) {
  const change = useChangeEnvironment(site.name);
  const done = useSiteDone(site.name);
  const name = asked.environment ?? "";
  const send = (what: EnvironmentChange, say: (answer: EnvironmentChanged) => string, target = name) =>
    change.mutate({ ...what, name: target, version: fresh ? undefined : versionOf(facts, name) }, { onSuccess: (a) => { onClose(); done(say(a), a.undo); } });
  return { name, send, busy: change.isPending, error: change.error };
}

/** Who else changed it, over the words of the server. */
const useBefore = ({ site, asked }: DialogProps) => environmentOf(site, asked.environment ?? "");

export function OfflineSheet(props: DialogProps) {
  const [message, setMessage] = useState("");
  const [back, setBack] = useState("");
  const { name, send, busy, error } = useSend(props);
  const at = momentOf(back, homeZone())?.at;
  const submit = () => send({ status: "offline", message: message.trim(), back_at: at?.toISOString() }, () => `${name} is offline`);
  return (
    <FormSheet title={`Take ${name} offline`} about={props.site.name} act="Take offline" acting="Taking it offline…" fault="The environment is still online" danger dirty={Boolean(message || back)} busy={busy} error={error} onSubmit={submit} onClose={props.onClose}>
      <TextAreaField label="Message for visitors" max={1000} help="Visitors see this text instead of the site. Links and formatting are not possible." value={message} onChange={setMessage} />
      <DateTimeField label="Expected back" when="future" help={`Visitors see this time. ${name} stays offline until you bring it online.`} value={back} onChange={setBack} />
      <div role="group" aria-label="Preview of the page that visitors see" className="grid gap-1 rounded-md border bg-muted px-3 py-2.5 wrap-anywhere">
        <span className="text-muted-foreground">Visitors see:</span>
        <p className="whitespace-pre-line">{message.trim() || SAY_OFFLINE}</p>
        {at && at > new Date() && <p>Expected back: {sayBack(at)}</p>}
      </div>
    </FormSheet>
  );
}

const withScheme = (typed: string) => (typed.trim() && !/^[a-z]+:/i.test(typed.trim()) ? `https://${typed.trim()}` : typed.trim());

function redirectProblem(typed: string, own: string[]): string {
  const to = withScheme(typed);
  if (to.length > 2048) return "This address is too long. It can have up to 2,048 characters.";
  if (!/^https:\/\//i.test(to)) return "The address has to start with https://";
  if (!/^https:\/\/[^/\s]+\.[^/\s.]+\S*$/i.test(to)) return "This is not a complete web address.";
  const host = bareAddress(to.toLowerCase()).split(/[/?#:]/)[0]!;
  return own.includes(host) ? "This address belongs to this site. Visitors would be sent in a circle." : "";
}

interface Redirect { to: string; same: boolean }

const redirectOf = (e?: SiteEnvironment): Redirect & { on: boolean } => ({ to: e?.redirect_to ?? "", same: e?.keep_path === true, on: e !== undefined && statusOf(e) === "redirect" });
const hostsOf = (site: Site) => [...site.domains.map((d) => d.hostname), ...Object.values(site.pages_addresses).map(bareAddress), mainAddress(site)].filter(Boolean);

/** Somebody else has to agree first. */
function useAsks(e?: SiteEnvironment): boolean {
  const admin = useAuthStore((s) => s.user?.is_admin ?? false);
  return e?.requires_approval === true && !admin;
}

export function RedirectSheet(props: DialogProps) {
  const { site } = props;
  const before = useBefore(props);
  const first = redirectOf(before);
  const [{ to, same }, setForm] = useState<Redirect>(first);
  const [reason, setReason] = useState("");
  const asks = useAsks(before);
  const { name, send, busy, error } = useSend(props);
  const own = hostsOf(site);
  const target = withScheme(to);
  const submit = () =>
    send({ status: "redirect", redirect_to: target, keep_path: same, ...(asks && { reason: reason.trim() }) }, (a) => (waits(a) ? "Approval requested" : `${name} redirects to ${bareAddress(target).slice(0, 80)}`));
  return (
    <FormSheet
      title={`${first.on ? "Change the redirect of" : "Redirect"} ${name}`}
      about={site.name}
      act={asks ? "Request approval" : "Redirect"}
      acting="Saving…"
      fault="The redirect was not saved"
      dirty={to !== first.to || same !== first.same || reason !== ""}
      busy={busy}
      error={error}
      onSubmit={submit}
      onClose={props.onClose}
    >
      <p>Visitors are sent to another website. This ends as soon as you bring the environment online again.</p>
      <TextField label="Web address of the other website" required example="https://status.example.com" missing="Type a web address." value={to} onChange={(next) => setForm({ to: next, same })} check={(v) => redirectProblem(v, own)} />
      <CheckField label="Send visitors to the same page there" help="Turn this on if the other website has the same pages at the same addresses." value={same} onChange={(next) => setForm({ to, same: next })} />
      {target !== "" && redirectProblem(to, own) === "" && <Example from={bareAddress(site.addresses[name] ?? "") || site.name} to={target} same={same} />}
      {asks && <TextAreaField label="Reason" max={2000} help="An administrator reads this and decides. Until then, visitors see the site as before." value={reason} onChange={setReason} />}
    </FormSheet>
  );
}

const Example = ({ from, to, same }: Redirect & { from: string }) => (
  <div className="grid gap-1 rounded-md border bg-muted px-3 py-2.5 wrap-anywhere">
    <span className="text-muted-foreground">Example:</span>
    <p>{from}/opening-hours opens {same ? `${to.replace(/\/+$/, "")}/opening-hours` : to}</p>
  </div>
);

/** The order of the environments, with one of them marked. */
function Order({ names, on }: { names: string[]; on: string }) {
  return (
    <ol aria-label="Order of the environments" className="flex flex-wrap gap-1.5">
      {names.map((n) => <li key={n} className={n === on ? "rounded-md border border-primary bg-card px-2 py-1 font-semibold" : "rounded-md border bg-muted px-2 py-1"}>{n}</li>)}
    </ol>
  );
}

const NAME_HELP = "Small letters, numbers and dashes.";
const roomOf = (room?: number) => Math.min(32, room ?? 32);

export function AddSheet(props: DialogProps) {
  const { site } = props;
  const places = placesFor(site);
  const [typed, setTyped] = useState("");
  const [after, setAfter] = useState(places[places.length - 1]!);
  const { send, busy, error } = useSend(props, true);
  const room = roomOf(site.environment_name_room);
  const name = slugOf(typed);
  const address = name && !nameProblem(site, name) && addressFor(site, name);
  return (
    <FormSheet title="Add an environment" about={site.name} act="Add environment" acting="Adding…" fault="The environment was not added" dirty={typed !== ""} busy={busy} error={error} onSubmit={() => send({ after }, () => `${name} is added. Promote a release from ${after} to start it.`, name)} onClose={props.onClose}>
      <TextField label="Name" required max={room} example="test" missing="Type a name." help={`${NAME_HELP} The name is part of the web address.${room < 32 ? " It has to be short because the name of the site is long." : ""}`} value={typed} onChange={setTyped} check={(v) => nameProblem(site, slugOf(v))} />
      {address && <p className="text-muted-foreground wrap-anywhere">Its address will be {address}.</p>}
      <ListField label="Position" required help="dev stays the first environment, and prod stays the last." value={after} onChange={setAfter} options={places.map((n) => ({ value: n, label: `After ${n}` }))} />
      <Order names={orderWith(site, name || "New environment", after)} on={name || "New environment"} />
    </FormSheet>
  );
}

export function RenameSheet(props: DialogProps) {
  const { site } = props;
  const { name, send, busy, error } = useSend(props);
  const [typed, setTyped] = useState(name);
  const to = slugOf(typed);
  const now = addressFor(site, name);
  return (
    <FormSheet title={`Rename ${name}`} about={site.name} act="Rename" acting="Renaming…" fault="The environment was not renamed" dirty={typed !== name} busy={busy} error={error} onSubmit={() => send({ rename_to: to }, () => `${name} is now called ${to}`)} onClose={props.onClose}>
      <TextField label="New name" required max={roomOf(site.environment_name_room)} missing="Type a name." help={NAME_HELP} value={typed} onChange={setTyped} check={(v) => nameProblem(site, slugOf(v), name)} />
      {now && !nameProblem(site, to, name) && (
        <>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-0.5 wrap-anywhere">
            <dt className="text-muted-foreground">Address now</dt><dd>{now}</dd>
            <dt className="text-muted-foreground">New address</dt><dd>{addressFor(site, to)}</dd>
          </dl>
          <Note tone="warn" title="The old address stops working at once.">Links to it in assets, knowledge pages and automations stop working too.</Note>
          <p className="text-muted-foreground">Releases, access, domains and history are kept.</p>
        </>
      )}
    </FormSheet>
  );
}

export function MoveSheet(props: DialogProps) {
  const { site } = props;
  const { name, send, busy, error } = useSend(props);
  const was = site.environments[site.environments.findIndex((e) => e.name === name) - 1]?.name ?? DEV;
  const [after, setAfter] = useState(was);
  const submit = () => (after === was ? props.onClose() : send({ after }, () => `${name} is moved`));
  return (
    <FormSheet title={`Move ${name}`} about={site.name} act="Move" acting="Moving…" fault="The environment was not moved" dirty={after !== was} busy={busy} error={error} onSubmit={submit} onClose={props.onClose}>
      <RadioField label="New position" help="It receives its releases from the environment before it." value={after} onChange={setAfter} options={placesFor(site, name).map((n) => ({ value: n, label: `After ${n}` }))} />
      <Order names={orderWith(site, name, after)} on={name} />
    </FormSheet>
  );
}

const NONE = "-";

function helpFor(name: string, release: number) {
  if (name === DEV) return "Visitors see each change at once.";
  return release > 0 ? `Release ${sayCount(release)}` : "It has no release yet.";
}

export function MainSheet({ site, onClose }: DialogProps) {
  const now = site.main_environment || NONE;
  const [chosen, setChosen] = useState(now);
  const done = useSiteDone(site.name);
  const save = useMutation({ mutationFn: () => setMainEnvironment(site.name, chosen === NONE ? "" : chosen) });
  const submit = () => {
    if (chosen === now) return onClose();
    save.mutate(undefined, {
      onSuccess: () => {
        onClose();
        done(chosen === NONE ? "The main address opens no environment" : `The main address opens ${chosen}`, () => setMainEnvironment(site.name, site.main_environment));
      },
    });
  };
  return (
    <FormSheet title="Main address" about={mainAddress(site) || site.name} act="Save" acting="Saving…" fault="The main address was not changed" dirty={chosen !== now} busy={save.isPending} error={save.error} onSubmit={submit} onClose={onClose}>
      <RadioField
        label="Environment that it opens"
        value={chosen}
        onChange={setChosen}
        options={[...site.environments.map((e) => ({ value: e.name, label: e.name, help: helpFor(e.name, e.release) })), { value: NONE, label: "None", help: "Visitors see “Not found” at this address." }]}
      />
      {chosen !== now && (
        <div className="grid gap-1.5 wrap-anywhere">
          {now !== NONE && <p>{now} then opens only at its own addresses, such as {addressFor(site, now)}.</p>}
          {chosen !== NONE && <p>The address {addressFor(site, chosen)} still opens {chosen} too.</p>}
          <p className="text-muted-foreground">{site.domains.length > 0 ? "Your own domains do not change." : "People still have to sign in at each of these addresses."}</p>
        </div>
      )}
    </FormSheet>
  );
}

/** What has to be done before it can be removed. */
function inTheWay({ site, asked }: DialogProps, admin: boolean): string[] {
  const name = asked.environment!;
  const domains = site.domains.filter((d) => d.environment === name);
  const used = (site.applications ?? []).filter((a) => a.environments.includes(name));
  return [
    ...(domains.length > 0 ? [`It has ${domains.length === 1 ? `the domain ${domains[0]!.hostname}` : plural(domains.length, "domain")}. Remove ${domains.length === 1 ? "it" : "them"} in Domains first.`] : []),
    ...(site.main_environment === name ? ["The main address opens it. Choose another environment for the main address first."] : []),
    ...(used.length > 0 ? [`The application ${used[0]!.name} uses it. Remove it from the application first.`] : []),
    ...(environmentOf(site, name)?.requires_approval && !admin ? ["Changes to it need an approval, so only an administrator can remove it."] : []),
  ];
}

export function RemoveSheet(props: DialogProps) {
  const { site, asked, onClose } = props;
  const name = asked.environment!;
  const admin = useAuthStore((s) => s.user?.is_admin ?? false);
  const done = useSiteDone(site.name);
  const remove = useMutation({ mutationFn: () => removeEnvironment(site.name, name) });
  const first = inTheWay(props, admin);
  const i = site.environments.findIndex((e) => e.name === name);
  if (first.length > 0) {
    return (
      <AskSheet title={`${name} cannot be removed yet`} no="Close" onClose={onClose}>
        <ul className="grid list-disc gap-1 pl-5 wrap-anywhere">{first.map((t) => <li key={t}>{t}</li>)}</ul>
      </AskSheet>
    );
  }
  const address = bareAddress(site.pages_addresses[name] ?? "");
  return (
    <AskSheet title={`Remove the environment ${quoted(name)}?`} act="Remove environment" no="Keep it" danger busy={remove.isPending && "Removing…"} failure={remove.error && `${name} was not removed: ${remove.error.message}`} onClose={onClose} onAct={() => remove.mutate(undefined, { onSuccess: () => { onClose(); done(`${name} is removed`); } })}>
      {address && <p className="wrap-anywhere">{address} stops working at once.</p>}
      <p>People who can open only {name} lose their access to the site. Requests for approval are cancelled.</p>
      <p>{site.environments[i + 1]?.name} then receives its releases from {site.environments[i - 1]?.name}. The history is kept.</p>
    </AskSheet>
  );
}

