import { useState } from "react";
import {
  useRemoveIdentityProvider,
  useSetIdentityProvider,
  type ApplicationIdentityProvider,
  type ApplicationIdentityResult,
} from "@/api/portal/hooks/applicationIdentity";
import type { ApplicationDetail } from "@/api/portal/hooks/applications";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { errorText } from "./applicationFormat";
import { Field } from "./NewApplicationDialog";

// IdentityProviderDialog names or changes the identity provider an
// application environment signs people in through (#2878). The client secret
// is chosen as a stored secret's name and never typed. A refusal is shown
// under the field it names (the server's refusal opens with the field), and a
// change that waits on Approvals says so and links to the request.

const HOURS = 3600;

/** fieldOf is the field a refusal names ("issuer: ..."), "" for none. */
export function fieldOf(message: string): string {
  const m = /^(issuer|client_id|client_secret|scopes|session_seconds|idle_seconds|signed_out_redirect):\s*/.exec(message);
  return m ? m[1]! : "";
}

/** callbackAddresses are the redirect addresses to register at the provider for env. */
export function callbackAddresses(detail: ApplicationDetail, env: string, pagesDomain: string, secure: boolean): string[] {
  if (!pagesDomain) return [];
  const scheme = secure ? "https" : "http";
  const out = (detail.site_parts ?? [])
    .map((p) => p.part_id.split("/"))
    .filter(([site, siteEnv]) => site && siteEnv === env)
    .map(([site]) => `${scheme}://${site}--${env}.${pagesDomain}/_auth/app/callback`);
  const envs = detail.application.environments ?? [];
  if (envs[envs.length - 1]?.name === env) out.push(`${scheme}://${detail.application.name}.${pagesDomain}/_auth/app/callback`);
  return out;
}

/** Draft is the dialog's fields as typed. */
interface Draft {
  issuer: string;
  clientID: string;
  secret: string;
  scopes: string;
  subject: string;
  email: string;
  name: string;
  roles: string;
  verified: boolean;
  lasts: string;
  idle: string;
  after: string;
}

const defaults: Omit<ApplicationIdentityProvider, "updated_at"> = {
  environment: "",
  issuer: "",
  client_id: "",
  client_secret: "",
  scopes: ["openid", "email", "profile"],
  claim_subject: "sub",
  claim_email: "email",
  claim_name: "name",
  claim_roles: "",
  require_verified_email: true,
  session_seconds: 8 * HOURS,
  idle_seconds: HOURS,
  signed_out_redirect: "/",
};

/** draftOf is the fields a provider fills, the defaults for a new one. */
export function draftOf(current?: ApplicationIdentityProvider): Draft {
  const p = { ...defaults, ...current };
  return {
    issuer: p.issuer,
    clientID: p.client_id,
    secret: p.client_secret,
    scopes: p.scopes.join(" "),
    subject: p.claim_subject,
    email: p.claim_email,
    name: p.claim_name,
    roles: p.claim_roles ?? "",
    verified: p.require_verified_email,
    lasts: String(p.session_seconds / HOURS),
    idle: String(p.idle_seconds / HOURS),
    after: p.signed_out_redirect ?? "/",
  };
}

/** inputOf is what saving d for env sends. */
export function inputOf(d: Draft, env: string) {
  return {
    environment: env,
    issuer: d.issuer.trim(),
    client_id: d.clientID.trim(),
    client_secret: d.secret.trim(),
    scopes: d.scopes.split(/\s+/).filter(Boolean),
    claim_subject: d.subject.trim(),
    claim_email: d.email.trim(),
    claim_name: d.name.trim(),
    claim_roles: d.roles.trim(),
    require_verified_email: d.verified,
    session_seconds: Math.round(Number(d.lasts) * HOURS),
    idle_seconds: Math.round(Number(d.idle) * HOURS),
    signed_out_redirect: d.after.trim(),
  };
}

const complete = (d: Draft) => d.issuer.trim() !== "" && d.clientID.trim() !== "" && d.secret.trim() !== "";

interface Props {
  detail: ApplicationDetail;
  env: string;
  current?: ApplicationIdentityProvider;
  pagesDomain: string;
  onClose: () => void;
}

export function IdentityProviderDialog({ detail, env, current, pagesDomain, onClose }: Props) {
  const app = detail.application;
  const set = useSetIdentityProvider(app.id);
  const remove = useRemoveIdentityProvider(app.id);
  const [draft, setDraft] = useState<Draft>(() => draftOf(current));
  const [failure, setFailure] = useState<string | null>(null);
  const [waiting, setWaiting] = useState<ApplicationIdentityResult | null>(null);
  const secure = typeof window !== "undefined" && window.location.protocol === "https:";

  const save = () => {
    setFailure(null);
    set.mutate(inputOf(draft, env), {
      onSuccess: (res) => (res.status === "awaiting_approval" ? setWaiting(res) : onClose()),
      onError: (e: unknown) => setFailure(errorText(e, "The identity provider could not be saved")),
    });
  };
  const removeIt = () =>
    remove.mutate(
      { environment: env },
      {
        onSuccess: onClose,
        onError: (e: unknown) => setFailure(errorText(e, "The identity provider could not be removed")),
      },
    );

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-w-2xl" data-testid="identity-provider-dialog">
        <DialogHeader>
          <DialogTitle>Identity provider for {env}</DialogTitle>
          <DialogDescription>
            People this provider signs in use {app.name}'s {env} sites and endpoints without a platform account.
          </DialogDescription>
        </DialogHeader>
        {waiting ? (
          <WaitingNotice env={env} waiting={waiting} />
        ) : (
          <ProviderFields draft={draft} setDraft={setDraft} failure={failure} callbacks={callbackAddresses(detail, env, pagesDomain, secure)} />
        )}
        <DialogFooter className="flex flex-wrap justify-between gap-2 sm:justify-between">
          {current && !waiting ? (
            <Button variant="outline" className="border-destructive/40 text-destructive" disabled={remove.isPending} onClick={removeIt}>
              Remove identity provider
            </Button>
          ) : (
            <span />
          )}
          <div className="flex gap-2">
            <Button variant="outline" onClick={onClose}>
              {waiting ? "Close" : "Cancel"}
            </Button>
            {!waiting && (
              <Button onClick={save} disabled={set.isPending || !complete(draft)}>
                Save
              </Button>
            )}
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function WaitingNotice({ env, waiting }: { env: string; waiting: ApplicationIdentityResult }) {
  return (
    <div role="status" className="space-y-2 rounded-lg border border-amber-300 bg-amber-50 p-3 text-sm dark:border-amber-800 dark:bg-amber-950">
      <p className="font-semibold">Waiting for approval</p>
      <p>{env} requires approval, so naming its identity provider waits in Approvals until an administrator decides. Nothing changes until then.</p>
      {waiting.approval && (
        <a className="underline" href={`/portal/approvals?request=${encodeURIComponent(waiting.approval.id)}`}>
          Open the request
        </a>
      )}
    </div>
  );
}

interface FieldsProps {
  draft: Draft;
  setDraft: (d: Draft) => void;
  failure: string | null;
  callbacks: string[];
}

function ProviderFields({ draft, setDraft, failure, callbacks }: FieldsProps) {
  const field = failure ? fieldOf(failure) : "";
  const errorFor = (f: string) => (failure && field === f ? failure.replace(/^[a-z_]+:\s*/, "") : undefined);
  const text = (key: keyof Draft, id: string, extra?: { placeholder?: string; inputMode?: "decimal" }) => (
    <Input id={id} value={String(draft[key])} onChange={(e) => setDraft({ ...draft, [key]: e.target.value })} {...extra} />
  );
  return (
    <div className="max-h-[70vh] space-y-3 overflow-y-auto pr-1">
      <Field id="idp-issuer" label="Issuer" error={errorFor("issuer")}>
        {text("issuer", "idp-issuer", {
          placeholder: "https://auth.example.com/realms/staff",
        })}
      </Field>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field id="idp-client" label="Client ID" error={errorFor("client_id")}>
          {text("clientID", "idp-client")}
        </Field>
        <Field
          id="idp-secret"
          label="Client secret (a stored secret's name)"
          help="A stored secret whose uses include application_identity. Admin › Secrets. The secret itself is never typed here."
          error={errorFor("client_secret")}
        >
          {text("secret", "idp-secret", { placeholder: "partner-portal-oidc" })}
        </Field>
      </div>
      <Field id="idp-scopes" label="Scopes" error={errorFor("scopes")}>
        {text("scopes", "idp-scopes")}
      </Field>
      <fieldset className="grid gap-3 rounded-lg border p-3 sm:grid-cols-2">
        <legend className="px-1 text-xs font-semibold">Claims</legend>
        <Field id="idp-subject" label="Subject">
          {text("subject", "idp-subject")}
        </Field>
        <Field id="idp-email" label="Email">
          {text("email", "idp-email")}
        </Field>
        <Field id="idp-name" label="Name">
          {text("name", "idp-name")}
        </Field>
        <Field id="idp-roles" label="Roles (optional path)">
          {text("roles", "idp-roles", { placeholder: "realm_access.roles" })}
        </Field>
      </fieldset>
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" checked={draft.verified} onChange={(e) => setDraft({ ...draft, verified: e.target.checked })} />
        Require a verified email
      </label>
      <div className="grid gap-3 sm:grid-cols-3">
        <Field id="idp-lasts" label="Session lasts (hours)" error={errorFor("session_seconds")}>
          {text("lasts", "idp-lasts", { inputMode: "decimal" })}
        </Field>
        <Field id="idp-idle" label="Ends after idle (hours)" error={errorFor("idle_seconds")}>
          {text("idle", "idp-idle", { inputMode: "decimal" })}
        </Field>
        <Field id="idp-after" label="After sign-out" error={errorFor("signed_out_redirect")}>
          {text("after", "idp-after")}
        </Field>
      </div>
      <CallbackList callbacks={callbacks} />
      {failure && !field && (
        <Alert variant="destructive">
          <AlertDescription>{failure}</AlertDescription>
        </Alert>
      )}
    </div>
  );
}

function CallbackList({ callbacks }: { callbacks: string[] }) {
  if (callbacks.length === 0) return null;
  return (
    <div className="space-y-1 rounded-lg border bg-muted/40 p-3" data-testid="identity-callbacks">
      <p className="text-xs font-semibold">Redirect addresses to register at the provider</p>
      {callbacks.map((c) => (
        <code key={c} className="block break-all text-xs">
          {c}
        </code>
      ))}
      <p className="text-xs text-muted-foreground">An added domain adds its own: https://&lt;domain&gt;/_auth/app/callback.</p>
    </div>
  );
}
