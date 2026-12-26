import * as React from "react";
import { LogIn, RefreshCw } from "lucide-react";

import type { ConnectionSignIn, ListedConnection } from "@/api/admin/hooks/connectionList";
import { useConnectionSettings, useOAuthClient, useRegisterAgain, useRenewSignIn, useSignInHistory, type OAuthRegistration, type SignInEvent } from "@/api/admin/hooks/connectionPage";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Person } from "@/components/patterns/Person";
import { SectionCard } from "@/components/patterns/SectionCard";
import { FactRow, FactRows } from "@/components/reading/FactCard";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Status, StatusMark } from "@/components/ui/status";
import { CopyId, When } from "@/components/ui/values";
import type { Tone } from "@/lib/status";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { Beside, Few, Loaded } from "./parts";
import { lostOf, LOST, type Lost } from "./signIn";
import { sayReason } from "./words";

// The sign-in of a connection: whether it holds, until when, and what happened
// to it (#3462).

interface Props {
  connection: ListedConnection;
  signIn: { start: () => void; going: boolean; error?: string };
}

const NOTHING_TO_RENEW = " gave the portal nothing to renew the sign-in with. A permission for that is often missing in the settings, such as offline_access or refresh_token.";

interface Said { title: React.ReactNode; tone: Tone; text?: React.ReactNode }

/** What to say first: the title, its sign, and one sentence. */
function sayOf(s: ConnectionSignIn, lost: Lost): Said {
  const named = (other: string) => <b className="font-normal wrap-anywhere">{s.service || other}</b>;
  const service = named("The service");
  if (lost) return { ...LOST[lost], tone: "bad" };
  if (s.state === "ok") return sayGood(s, service);
  if (s.state === "never") return { title: "Nobody has signed in yet", tone: "warn", text: <>A person signs in once at {named("the service")}. From then on the portal renews the sign-in by itself, also for automations at night.</> };
  if (s.state === "unknown") return { title: "The state of the sign-in is not known", tone: "wait", text: "It could not be loaded. Calls may still work." };
  if (s.state === "not_renewed") return { title: "The last renewal failed", tone: "warn", text: "The portal tries again by itself every few minutes. Calls work until the current sign-in ends." };
  return { title: "The sign-in ended", tone: "bad", text: whyEnded(s, service) };
}

function sayGood(s: ConnectionSignIn, service: React.ReactNode): Said {
  if (!s.renews && s.ends_at) return { title: <>Signed in until <When at={s.ends_at} /></>, tone: "warn", text: <>{service}{NOTHING_TO_RENEW} Then calls fail and someone has to sign in again.</> };
  if (s.ends_soon && s.ends_at) return { title: <>Sign in again before the end: <When at={s.ends_at} /></>, tone: "warn", text: "Then the longest time for this sign-in is over, and calls fail." };
  return { title: "Signed in", tone: "ok" };
}

function whyEnded(s: ConnectionSignIn, service: React.ReactNode): React.ReactNode {
  const when = s.changed_at && <> <When at={s.changed_at} /></>;
  if (s.reason === "no_refresh_token") return <>{service}{NOTHING_TO_RENEW}</>;
  if (s.reason === "max_lifetime" || s.reason === "refresh_expired") return <>{service} allows a sign-in only for a certain time, and that time was over{when}.</>;
  return <>{service} refused to renew it{when}. Often someone took back the permission there, or changed a password.</>;
}

function Facts({ s }: { s: ConnectionSignIn }) {
  if (s.state === "never") return null;
  const ended = s.state === "ended";
  return (
    <FactRows>
      {s.by && <FactRow label="Signed in by"><Person email={s.by} />{s.at && <>, <When at={s.at} /></>}</FactRow>}
      {!ended && <FactRow label="Last renewed">{s.renewed_at ? <When at={s.renewed_at} /> : "Never"}</FactRow>}
      {!ended && <FactRow label="Ends">{s.ends_at ? <><When at={s.ends_at} />, then someone has to sign in again</> : "No end is known. The portal renews it."}</FactRow>}
    </FactRows>
  );
}

const isUrgent = (s: ConnectionSignIn) => s.state === "never" || s.state === "ended" || s.ends_soon;
const canRenew = (s: ConnectionSignIn) => s.renews && (s.state === "ok" || s.state === "not_renewed");

function Doing({ connection, signIn }: Props) {
  const renew = useRenewSignIn(connection);
  const s = connection.sign_in!;
  const never = s.state === "never";
  const renewNow = () => renew.mutate(undefined, { onSuccess: () => toast({ text: "The sign-in is renewed" }) });
  return (
    <>
      {renew.error && <Note tone="error" title="It was not renewed.">{sayReason(renew.error.message)}</Note>}
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant={isUrgent(s) ? "default" : "outline"} busy={signIn.going && "Opening…"} onClick={signIn.start}><LogIn aria-hidden />{never ? "Sign in" : "Sign in again"}</Button>
        {canRenew(s) && <Button type="button" variant="outline" busy={renew.isPending && "Renewing…"} onClick={renewNow}><RefreshCw aria-hidden />Renew now</Button>}
      </div>
      <p className="text-xs text-muted-foreground">You go to {s.service || "the page of the service"} in this tab and come back here. The portal can then do what your account there may do.</p>
    </>
  );
}

function Main({ connection, signIn, lost, automatic, onRegister }: Props & { lost: Lost; automatic: boolean; onRegister: () => void }) {
  const s = connection.sign_in!;
  const { title, tone, text } = sayOf(s, lost);
  return (
    <SectionCard title={<span className="inline-flex items-baseline gap-1.75"><StatusMark tone={tone} /><span>{title}</span></span>}>
      <div className="grid gap-2.5">
        {text && <p>{text}</p>}
        {signIn.error && <Note tone="error" title="The sign-in page could not be opened.">{signIn.error}</Note>}
        {!lost && <Doing connection={connection} signIn={signIn} />}
        {lost && automatic && <div><Button type="button" onClick={onRegister}>{lost === "none" ? "Register" : "Register again…"}</Button></div>}
        <Facts s={s} />
      </div>
    </SectionCard>
  );
}

const EVENTS: Record<string, [Tone, string]> = {
  connect_started: ["wait", "Someone started to sign in"],
  connect_completed: ["ok", "Signed in"],
  connect_canceled: ["off", "The sign-in was cancelled"],
  connect_failed: ["bad", "The sign-in did not work"],
  refresh_succeeded: ["ok", "Renewed"],
  refresh_failed_transient: ["warn", "Not renewed, the portal tries again"],
  refresh_failed_revoked: ["bad", "The sign-in service ended the sign-in"],
  refresh_skipped_no_token: ["warn", "Not renewed. The service gave the portal nothing to renew it with"],
  refresh_skipped_expired: ["warn", "The longest time for this sign-in is over"],
  refresh_rotation_persistence_failed: ["bad", "The new sign-in could not be saved"],
  token_deleted_revoked: ["off", "The sign-in was deleted, because the service had ended it"],
  token_deleted_admin: ["off", "The sign-in was deleted"],
  client_registered: ["ok", "The portal registered itself"],
};

function Event({ event: e }: { event: SignInEvent }) {
  const [tone, word] = EVENTS[e.type] ?? ["off", e.type.replace(/_/g, " ")];
  const several = e.count > 1;
  return (
    <li className="border-b py-1.5 last:border-b-0">
      <Status tone={tone} word={several ? `${word}, ${plural(e.count, "time")}` : word} />
      <span className="block wrap-anywhere text-muted-foreground">
        {e.by && <><Person email={e.by} />, </>}
        {several && (e.by ? "last " : "Last ")}<When at={e.at} />{several && e.since && <>, first <When at={e.since} /></>}
        {e.reason && `. The service said: ${sayReason(e.reason)}`}
      </span>
    </li>
  );
}

const FEW = 6;

function Happened({ connection }: { connection: ListedConnection }) {
  const asked = useSignInHistory(connection);
  const none = connection.sign_in?.state === "never" ? "Nothing yet." : "No events are recorded.";
  return (
    <SectionCard title="What happened">
      <Loaded from={asked} what="What happened to the sign-in">
        {({ items, whole, total }) => (
          <>
            {items.length === 0 && <p>{none}</p>}
            <Few items={items} few={FEW} idOf={(e) => e.id}>{(e) => <Event event={e} />}</Few>
            {(!whole || total > items.length) && <p className="text-xs text-muted-foreground">The latest {items.length} are shown.</p>}
          </>
        )}
      </Loaded>
    </SectionCard>
  );
}

const howKnown = (client: OAuthRegistration | null | undefined, lost: Lost): string => {
  if (!client) return "Entered in the settings";
  if (lost === "none") return "Not registered";
  return client.method === "metadata_document" ? "Known by a document that the portal publishes" : "Registered by the portal itself";
};

/** A registration that the portal made by itself: since when, and until when its secret works. */
function Registered({ client, lost }: { client: OAuthRegistration; lost: Lost }) {
  return (
    <>
      {client.registered_at && <FactRow label={client.method === "metadata_document" ? "Since" : "Registered"}>{client.registered_by && <><Person email={client.registered_by} />, </>}<When at={client.registered_at} /></FactRow>}
      {client.secret_expires_at && <FactRow label="Client secret">{lost === "secret" ? "Expired " : "Expires "}<When at={client.secret_expires_at} /></FactRow>}
    </>
  );
}

/** The client that somebody entered in the settings. */
const useEntered = (connection: ListedConnection) => useConnectionSettings(connection).data?.config.oauth_client_id ?? "";

interface KnownProps { connection: ListedConnection; client?: OAuthRegistration | null; pkceOff: boolean; lost: Lost }

/** How the service knows the portal: by a registration of its own, or by a client somebody entered. */
function Known({ connection, client, pkceOff, lost }: KnownProps) {
  const entered = useEntered(connection);
  const id = String(client?.client_id ?? entered);
  return (
    <FactRows>
      {connection.sign_in?.service && <FactRow label="Service">{connection.sign_in.service}</FactRow>}
      <FactRow label="Client">{howKnown(client, lost)}</FactRow>
      {id && <FactRow label="Client ID"><CopyId id={id} what="the client ID" /></FactRow>}
      {client && lost !== "none" && <Registered client={client} lost={lost} />}
      {pkceOff && <FactRow label="Extra protection">Off (PKCE). Turn it on in the settings if the service accepts it.</FactRow>}
    </FactRows>
  );
}

function KnownCard({ onRegister, ...props }: Omit<KnownProps, "pkceOff" | "client"> & { onRegister: () => void }) {
  const asked = useOAuthClient(props.connection);
  const own = asked.data?.registration;
  const again = own && !props.lost && own.method !== "metadata_document";
  return (
    <SectionCard title="How the portal is known there">
      <div className="grid gap-3">
        <Loaded from={asked} what="How the portal is known there">{(data) => <Known {...props} client={data.registration} pkceOff={Boolean(data.pkce_off)} />}</Loaded>
        {again && <div><Button type="button" variant="outline" onClick={onRegister}>Register again…</Button></div>}
      </div>
    </SectionCard>
  );
}

function AskRegister({ connection, lost, onClose }: { connection: ListedConnection; lost: Lost; onClose: () => void }) {
  const register = useRegisterAgain(connection);
  const first = lost === "none";
  const over = lost !== "" || connection.sign_in?.state !== "ok";
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={first ? "Register the portal?" : "Register the portal again?"}
      description={<>The portal registers at {connection.sign_in?.service || "the sign-in service"} as a new client{first ? "" : " and forgets the old one"}. {over ? "Then someone has to sign in." : "The sign-in ends, and calls fail until someone signs in again."}</>}
      confirmLabel={first ? "Register" : "Register again"}
      busyLabel="Registering…"
      destructive={!over}
      loading={register.isPending}
      error={register.error ? `The portal was not registered: ${register.error.message}` : undefined}
      onConfirm={() => register.mutate(undefined, { onSuccess: () => { toast({ text: "The portal is registered. Now sign in." }); onClose(); } })}
    />
  );
}

/** Whether the portal is still signed in to a service, and how to sign in again. */
export function SignInTab({ connection, signIn }: Props) {
  const client = useOAuthClient(connection);
  const [asking, setAsking] = React.useState(false);
  const registration = client.data?.registration;
  const lost = lostOf(registration, connection.sign_in?.state === "never");
  const shared = { connection, lost, onRegister: () => setAsking(true) };
  return (
    <>
      <Beside side={<KnownCard {...shared} />}>
        <Main {...shared} automatic={Boolean(registration)} signIn={signIn} />
        <Happened connection={connection} />
      </Beside>
      {asking && <AskRegister connection={connection} lost={lost} onClose={() => setAsking(false)} />}
    </>
  );
}
