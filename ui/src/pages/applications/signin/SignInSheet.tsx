import { useState } from "react";
import { Copy, KeyRound } from "lucide-react";

import { readSignIn, useSaveSignIn, useSignInFacts, useSignInServices, type SignInFacts, type SignInService } from "@/api/applications/signIn";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { Button, IconButton } from "@/components/ui/button";
import { RadioField, SwitchField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { DurationField } from "@/components/ui/quantity-field";
import { Loading, NotLoaded, Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { copyText } from "@/lib/copyLink";
import { useAuthStore } from "@/stores/auth";
import type { AppPage } from "../page/asks";
import { Buttons, refusal } from "../work/buttons";
import { AddressCheck, ConnectionTest } from "./SignInChecks";
import { checkIssuer, checkPath, differentIn, draftOf, LONGEST, MINUTE, needsApproval, NEW_SERVICE, serviceOf, TEXT_MOST, type Draft } from "./signInDraft";
import { SpecialistFields } from "./SpecialistFields";

interface Props extends AppPage {
  environment: string;
  onClose: () => void;
}

const Part = ({ title, children }: { title: string; children: React.ReactNode }) => (
  <section aria-label={title} className="grid grid-cols-[minmax(0,1fr)] gap-3">
    <h3 className="text-base font-semibold">{title}</h3>
    {children}
  </section>
);

/** What is entered at the other side first: the addresses people come back to. */
function Callbacks({ facts, environment }: { facts: SignInFacts; environment: string }) {
  const all = facts.callbacks ?? [];
  if (all.length === 0) return <Note tone="warn" title={`${environment} has no web address that people can open.`}>Add a site environment called {environment} to the application first.</Note>;
  return (
    <>
      <p className="text-muted-foreground">They are often called “redirect addresses” there. After signing in, people return to one of them.</p>
      <ul aria-label="Addresses for the sign-in service" className="divide-y">
        {all.map((a) => <li key={a} className="flex items-start gap-1 py-1"><span className="min-w-0 flex-1 self-center font-mono text-code wrap-anywhere">{a}</span><IconButton type="button" variant="ghost" label={`Copy ${a}`} onClick={() => copyText(a, "The address")}><Copy aria-hidden /></IconButton></li>)}
      </ul>
      {all.length > 1 && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => copyText(all.join("\n"), "The addresses")}>Copy all</Button>}
    </>
  );
}

interface FormPart {
  draft: Draft;
  put: (next: Partial<Draft>) => void;
}

function Lengths({ draft, put }: FormPart) {
  const { session, idle } = draft;
  return (
    <>
      <DurationField label="Longest time" required units={["m", "h", "d"]} min={MINUTE} max={LONGEST} value={session} onChange={(next) => put({ session: next })} help="Each person signs in again this long after signing in." />
      <DurationField label="Without activity" required units={["m", "h", "d"]} min={MINUTE} max={session ?? LONGEST} value={idle} onChange={(next) => put({ idle: next })} help="People who do nothing for this time sign in again." />
      <RadioField
        label="After signing out, people see"
        value={draft.out}
        onChange={(out) => put({ out })}
        options={[{ value: "page", label: "A page that says they are signed out" }, { value: "start", label: "The start page of the application" }, { value: "other", label: "Another page of the application" }]}
      />
      {draft.out === "other" && <TextField label="Path of the page" required max={TEXT_MOST} example="/goodbye" value={draft.outPath} onChange={(outPath) => put({ outPath })} check={checkPath} />}
      <SwitchField label="Only people with a confirmed email address" value={draft.require_verified_email} onChange={(on) => put({ require_verified_email: on })} help="The sign-in service tells if an address is confirmed." />
    </>
  );
}

function Values({ draft, put, facts, saved, id, environment }: FormPart & { facts: SignInFacts; saved: string[]; id: string; environment: string }) {
  const admin = useAuthStore((s) => s.isAdmin());
  const secrets = facts.secrets ?? [];
  return (
    <>
      <div className="grid gap-1.5">
        <TextField label="Address of the sign-in service" required max={TEXT_MOST} example="https://login.example.com" value={draft.issuer} onChange={(issuer) => put({ issuer })} check={checkIssuer} help="It is often called “issuer”." />
        {facts.may_check && <AddressCheck app={id} environment={environment} issuer={checkIssuer(draft.issuer) ? "" : draft.issuer.trim()} />}
      </div>
      <TextField label="Client ID" required max={TEXT_MOST} value={draft.client_id} onChange={(client_id) => put({ client_id })} help="The sign-in service shows it after you register this application there." />
      <PickOneField
        label="Client secret"
        required
        missing="Choose the secret."
        value={draft.secret}
        onChange={(secret) => put({ secret })}
        source={{ word: ["secret", "secrets"], placeholder: "Search secrets", items: secrets.map((name) => ({ id: name, name, icon: KeyRound })), whenEmpty: "No secret allows signing people in to applications yet." }}
        help={admin ? "Store the secret under Secrets first, for the use “sign people in to applications”. Then choose it here." : "Ask an administrator to store the secret first, for the use “sign people in to applications”. Then choose it here."}
      />
      {facts.may_check && <ConnectionTest app={id} environment={environment} input={serviceOf(draft)} saved={saved} />}
    </>
  );
}

/** Nothing has changed yet: somebody else has to allow it. */
function Waits({ environment, onClose, go }: Pick<Props, "environment" | "onClose" | "go">) {
  return (
    <Sheet open title="An administrator has to allow this change" onClose={onClose} dirty={false} footer={<><Button type="button" variant="outline" onClick={onClose}>Close</Button><Button type="button" onClick={() => go("/approvals")}>Open Approvals</Button></>}>
      <p>Only people can release to {environment}, so an administrator has to allow a new address, client ID, secret or information to ask for. Until then, people sign in as before.</p>
    </Sheet>
  );
}

/** Whether an administrator has to allow the change first. */
const asksFirst = ({ admin, detail, environment }: Props, old: SignInService | undefined, input: SignInService) =>
  !admin && detail.application.environments.find((e) => e.name === environment)?.who_may_release === "people" && needsApproval(old, input);

function Pending({ approval, go }: { approval: SignInFacts["approval"]; go: AppPage["go"] }) {
  if (!approval) return null;
  return <Note title="A change waits for an administrator.">Until it is allowed, people sign in as before. <Button type="button" variant="link" size="text" onClick={() => go(`/approvals/${encodeURIComponent(approval.id)}`)}>Open the request</Button></Note>;
}

function Form({ facts, old, saved, ...props }: Props & { facts: SignInFacts; old?: SignInService; saved: string[] }) {
  const { id, environment, detail, onClose } = props;
  const [start] = useState(() => draftOf(old ?? NEW_SERVICE));
  const [draft, setDraft] = useState(start);
  const [waits, setWaits] = useState(false);
  const save = useSaveSignIn(id, environment);
  const first = useSavedFirst<{ version: string; service?: SignInService }>({
    start: { version: facts.version, service: old },
    read: () => readSignIn(id, environment),
    differ: (was, theirs) => differentIn(was.service, theirs.service),
    onTheirs: (theirs) => setDraft(draftOf(theirs.service ?? NEW_SERVICE)),
  });
  const { version, service } = first.based;
  const put = (next: Partial<Draft>) => setDraft((was) => ({ ...was, ...next }));
  const input = serviceOf(draft);
  const dirty = JSON.stringify(input) !== JSON.stringify(service ? serviceOf(draftOf(service)) : serviceOf(start));
  const asks = asksFirst(props, service, input);
  if (waits) return <Waits {...props} />;
  const send = () => {
    if (!dirty) return onClose();
    return save.mutate({ input, old: service, version }, {
      onSuccess: (r) => (r.status === "awaiting_approval" ? setWaits(true) : onClose()),
      onError: (e) => void first.caught(e).then((clash) => clash && save.reset()),
    });
  };
  return (
    <Sheet
      open
      title={`Sign-in for ${environment}`}
      about={detail.application.name}
      onClose={onClose}
      dirty={dirty}
      busy={save.isPending}
      onSubmit={send}
      failure={first.note ?? refusal("The sign-in was not saved.", save.error, "People sign in as before.")}
      footer={<Buttons onClose={onClose} act={asks ? "Ask for approval" : "Save"} busy={save.isPending} again={save.isError} reason={first.note ? "Choose first which values to keep." : undefined} />}
    >
      <p>Connect the sign-in service that these people already use, for example the one of your company. They then need no account in the portal.</p>
      <Pending approval={facts.approval} go={props.go} />
      <Part title="1. Add these addresses to the sign-in service"><Callbacks facts={facts} environment={environment} /></Part>
      <Part title="2. Enter the values from the sign-in service"><Values draft={draft} put={put} facts={facts} saved={saved} id={id} environment={environment} /></Part>
      <Part title="3. Choose how long people stay signed in"><Lengths draft={draft} put={put} /></Part>
      <SpecialistFields draft={draft} put={put} />
      {old && facts.signed_in > 0 && dirty && <p className="text-muted-foreground">People who are signed in now stay signed in until their time ends.</p>}
    </Sheet>
  );
}

/** How people without a portal account sign in to an environment (#3372). */
export function SignInSheet(props: Props) {
  const { id, environment, onClose } = props;
  const facts = useSignInFacts(id, environment);
  const services = useSignInServices(id, true);
  const failed = facts.isError || services.isError;
  if (facts.data && services.data) return <Form {...props} facts={facts.data} old={services.data.of[environment]} saved={Object.values(services.data.of).map((s) => s.issuer)} />;
  return (
    <Sheet open title={`Sign-in for ${environment}`} onClose={onClose} dirty={false} footer={<Button type="button" variant="outline" onClick={onClose}>Close</Button>}>
      {failed ? <NotLoaded small what="The settings" still="People sign in as before." onRetry={() => { void facts.refetch(); void services.refetch(); }} /> : <Loading />}
    </Sheet>
  );
}
