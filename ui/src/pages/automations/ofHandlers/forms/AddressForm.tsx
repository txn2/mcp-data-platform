import { useMemo, useState } from "react";
import { Database, Users } from "lucide-react";

import { findPrincipals } from "@/api/automations/endpoints";
import { useOpenToAll, useOpenToAllChanged } from "@/api/automations/approval";
import { useFormQuestions } from "@/api/automations/code";
import type { HandlersOf, OfHandler } from "@/api/automations/of";
import type { NewerVersion } from "@/api/changes";
import { ChecksField, RadioField } from "@/components/ui/choice-field";
import { FormFold } from "@/components/ui/form-fold";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { NumberField, SizeField } from "@/components/ui/quantity-field";
import { Note } from "@/components/ui/say";
import { TextField } from "@/components/ui/text-field";
import { Fact, Facts } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import type { PickSource } from "@/lib/picker";
import { plural, sayCount } from "@/lib/values";
import { Texts } from "@/pages/settings/section/Texts";
import { ACCESS, slugOf } from "../../endpoints/endpointWords";
import { AddressField } from "../../endpoints/fields";
import type { One } from "../../page/useOne";
import { SavedSince, sayNewer } from "../../parts/SavedSince";
import { useReadVersion } from "../../parts/useReadVersion";
import { PreviewForm } from "../PreviewForm";
import { AccessFields, forWhom, type DraftProps, type Rights, type Stand } from "./AccessFields";
import { GB, isReady, MB, settingsOf, startOf, type AddressDraft } from "./addressDraft";
import { exampleOf, originOf, pathProblem, usedProblem, websiteProblem } from "./addressRules";
import type { FormProps } from "./HandlerForm";
import { HandlerWindow } from "./HandlerWindow";
import { useSaveHandler, type Said } from "./useSaveHandler";

// The address of an endpoint, or of a form that people fill in (#3411).

const DOES = [
  { value: "GET", label: "GET", help: "To read. Also answers HEAD" },
  { value: "POST", label: "POST", help: "To send something new" },
  { value: "PUT", label: "PUT", help: "To replace" },
  { value: "PATCH", label: "PATCH", help: "To change a part" },
  { value: "DELETE", label: "DELETE", help: "To delete" },
];
const MOST_WEBSITES = 20;

const sayNoPage = (problem = "") => (/application/i.test(problem) ? "The automation has to be part of an application. The application gives the page an address of its own." : "This portal has no address for web pages. An administrator sets one up in the configuration of the server.");

/** Only of an endpoint: what it answers with, and to which requests. */
function Answers({ d, set, of }: DraftProps & { of: HandlersOf }) {
  const { page_address: address, page_problem: problem } = of.endpoint ?? {};
  const page = d.answers === "page";
  const where = address?.replace(/[^/]*$/, slugOf(d.name) || "…");
  return (
    <>
      <RadioField
        label="It answers with"
        value={d.answers}
        onChange={(answers) => set({ answers })}
        options={[{ value: "api", label: "Data", help: "For programs and other pages, as JSON or text." }, { value: "page", label: "A web page", help: "People open it in the browser.", reason: problem ? sayNoPage(problem) : undefined }]}
      />
      {page && where && <p className="text-xs text-muted-foreground wrap-anywhere">Address of the page: {where}{d.path}</p>}
      <ChecksField label="What callers may do" required value={d.methods} onChange={(methods) => set({ methods })} options={DOES} error={page && d.methods.length > 0 && !d.methods.includes("GET") ? "A web page needs GET, so that the browser can open it." : undefined} />
    </>
  );
}

function sayWebsites(form: boolean, page: boolean): { label: string; help: string } {
  if (form) return { label: "Websites that show the form", help: "Only these websites can show the form in their pages. The address above works without them." };
  if (page) return { label: "Websites that may show or call it", help: "Only these websites can show the page inside their own pages, or call it. Opening the address works without them." };
  return { label: "Websites that may call it", help: "A page of another website can call it only if the website is on this list. Programs, and assets of this portal, do not need it." };
}

const Websites = ({ d, set, form }: DraftProps & { form: boolean }) => (
  <Texts {...sayWebsites(form, d.answers === "page")} one="website" max={MOST_WEBSITES} placeholder="https://www.example.com" check={websiteProblem} fix={originOf} value={d.websites} onChange={(websites) => set({ websites })} />
);

const USES: { key: "cdns" | "frames" | "connects" | "forms"; label: string; help: string }[] = [
  { key: "cdns", label: "It loads from", help: "Scripts, styles, pictures and fonts, such as https://cdn.example.com. *.example.com stands for all websites that end in example.com. *.com is not possible." },
  { key: "frames", label: "It shows inside the page", help: "Such as the card field of a payment service." },
  { key: "connects", label: "Its scripts call", help: "Besides its own address." },
  { key: "forms", label: "Its forms send to", help: "Also where people land after they sent it." },
];

function Uses({ d, set }: DraftProps) {
  const n = new Set(USES.flatMap((u) => d[u.key])).size;
  return (
    <FormFold label="What the page uses from other websites" about={n ? `${plural(n, "website")} allowed` : "Nothing. The page uses only its own address."}>
      {USES.map(({ key, label, help }) => <Texts key={key} label={label} one="website" max={MOST_WEBSITES} placeholder="https://cdn.example.com" help={help} check={usedProblem} fix={originOf} value={d[key]} onChange={(list) => set({ [key]: list })} />)}
    </FormFold>
  );
}

const MOST_REQUESTS = 100_000;

function PathField({ d, set }: DraftProps) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      <TextField label="Path after the address" code example="/{number}" help="For values in the address. The code gets what stands at {number}. {name...} at the end takes everything that follows." value={d.path} onChange={(path) => set({ path })} check={pathProblem} />
      {d.path && !pathProblem(d.path) && <p className="text-xs text-muted-foreground wrap-anywhere">For example: /endpoints/{slugOf(d.name) || "…"}{exampleOf(d.path)}</p>}
    </div>
  );
}

function InAMinute({ d, set }: DraftProps) {
  const top = d.perMinute ?? MOST_REQUESTS;
  const over = (n: number | null) => (n !== null && n > top ? `This can be at most ${sayCount(top)}, the limit for everyone.` : undefined);
  return (
    <>
      <NumberField label="Requests in a minute, from everyone" required min={1} max={MOST_REQUESTS} value={d.perMinute} onChange={(perMinute) => set({ perMinute })} help="From 1 to 100,000. More are refused until the next minute." />
      {d.access === "authenticated" && <NumberField label="Requests in a minute, from one caller" required min={1} max={MOST_REQUESTS} value={d.perCaller} onChange={(perCaller) => set({ perCaller })} help={`From 1 to ${sayCount(top)}, the limit for everyone. A caller is a person or an API key.`} error={over(d.perCaller)} />}
      <NumberField label="Requests in a minute, from one internet address" min={1} max={MOST_REQUESTS} empty="No limit" value={d.perAddress} onChange={(perAddress) => set({ perAddress })} help={`Up to ${sayCount(top)}, the limit for everyone. Leave it empty for no limit. People in the same office often share one internet address.`} error={over(d.perAddress)} />
    </>
  );
}

const sayLimits = ({ seconds, body, perMinute }: AddressDraft) => `${plural(seconds ?? 0, "second")}, ${formatBytes(body ?? 0)} a request, ${plural(perMinute ?? 0, "request")} a minute`;

function Limits({ d, set, form }: DraftProps & { form: boolean }) {
  return (
    <FormFold label={form ? "Limits" : "Limits and path"} about={sayLimits(d)}>
      {!form && <PathField d={d} set={set} />}
      <NumberField label="Longest time for one request" required unit="seconds" min={1} max={60} value={d.seconds} onChange={(seconds) => set({ seconds })} help="From 1 to 60. After that, the request is stopped." />
      <SizeField label="Largest request" required units={["KB", "MB"]} min={1024} max={64 * MB} value={d.body} onChange={(body) => set({ body })} help={form ? "Up to 64 MB. Files that people add count too." : "Up to 64 MB."} />
      <SizeField label="Memory for one request" required units={["MB", "GB"]} min={MB} max={GB} value={d.memory} onChange={(memory) => set({ memory })} help="From 1 MB to 1 GB." />
      <InAMinute d={d} set={set} />
    </FormFold>
  );
}

/** Where the answers of a form are kept. It is chosen once. */
function KeptIn({ d, set, of, now }: DraftProps & { of: HandlersOf; now?: OfHandler }) {
  const { form, form_connections: choices = [] } = of.endpoint ?? {};
  const kept = now?.form ?? form;
  if (kept) return <Facts><Fact label="Answers are kept in">The table <code className="font-mono text-code wrap-anywhere">{kept.table}</code> of {kept.connection}</Fact></Facts>;
  if (choices.length === 0) return <Note tone="warn" title="The form cannot be published yet.">No connection has a place for new tables, so the answers cannot be kept. An administrator can set one up in Connections.</Note>;
  const items = choices.map((name) => ({ id: name, name, icon: Database }));
  return <PickOneField label="Answers are kept in" required missing="Choose a connection." help="Only connections with a place for new tables are listed. It cannot be changed later." source={{ word: ["connection", "connections"], placeholder: "Search connections", items }} value={d.connection} onChange={(connection) => set({ connection })} />;
}

function Readers({ d, set, automation, names }: DraftProps & { automation: string; /** The encrypted questions. */ names: string[] }) {
  const source = useMemo<PickSource>(() => ({
    word: ["persona", "personas"],
    placeholder: "Search personas",
    search: async (text, signal) => {
      const { items } = await findPrincipals(automation, text, signal);
      const personas = items.filter((p) => p.principal_kind === "persona").map((p) => ({ id: p.principal, name: p.display_name || p.principal, icon: Users }));
      return { items: personas, total: personas.length };
    },
  }), [automation]);
  const quoted = names.map((n) => `“${n}”`).join(", ");
  return <PickManyField label="Who may read encrypted answers" help={`The form encrypts ${quoted}. Automations that run for these personas can read ${names.length > 1 ? "them" : "it"}. Administrators always can.`} source={source} known={d.readers.map((r) => ({ id: r, name: r, icon: Users }))} value={d.readers} onChange={(readers) => set({ readers })} />;
}

const SAID: Said = [
  ["Address", (h) => h.endpoint ?? ""],
  ["Who can call it", (h) => [ACCESS[h.auth_mode as keyof typeof ACCESS]?.name, ...(h.callers ?? [])].filter(Boolean).join(", ")],
  ["Callers may do", (h) => (h.methods ?? []).join(", ")],
  ["Websites", (h) => (h.allowed_origins ?? []).join(", ")],
  ["Path", (h) => h.path ?? ""],
  ["Limits", (h) => `${h.timeout_seconds} seconds, ${formatBytes(h.max_body_bytes ?? 0)}, ${h.rate_limit} requests a minute, ${h.caller_rate_limit} from one caller, ${h.ip_rate_limit || "no limit"} from one internet address`],
];

const WORDS = {
  endpoint: { add: "New endpoint", change: "Change the endpoint", send: "Add endpoint", done: "The endpoint is added" },
  form: { add: "Publish the form", change: "Change the form’s address and access", send: "Publish", done: "The form is published" },
};

const sayFailure = (failure: string, taken: boolean, newer: NewerVersion | null) => (taken ? "" : failure || (newer ? sayNewer(newer) : ""));
const isTaken = (failure: string) => /taken/i.test(failure);

/** The questions of the form whose answers are encrypted. */
function useEncrypted({ id, full }: One, form: boolean): string[] {
  const { data } = useFormQuestions(id, full.source, form);
  const labels = new Map(data?.fields?.map((q) => [q.name, q.label || q.name]));
  return (data?.enter ?? []).map((name) => labels.get(name) ?? name);
}

function OldAddress({ was, name, form }: { was?: string; name: string; form: boolean }) {
  const next = slugOf(name);
  if (!was || !next || next === was) return null;
  return <Note tone="warn" title="The old address stops working.">Links to it and {form ? "websites that show the form" : "programs that call it"} need the new one.</Note>;
}

/** Said before the fields. */
function Lead({ one, form, isNew }: { one: One; form: boolean; isNew: boolean }) {
  if (!one.full.contract.enabled) return <Note tone="warn" title="The automation is turned off.">You can save this. The address works when it is on again.</Note>;
  return form && isNew ? <div className="flex flex-wrap items-center gap-x-3 gap-y-2"><p className="flex-1 basis-56">Look at the form before you publish it.</p><PreviewForm one={one} label="Preview the form" /></div> : null;
}

function rightsOf(one: One, of: HandlersOf, form: boolean, approved: number, now?: OfHandler): Rights {
  const inApplication = of.environments.length > 0 || !/application/i.test(of.endpoint?.page_problem ?? "");
  return { form, admin: one.admin, now: now?.auth_mode, inApplication, approved: approved > 0 };
}

const sayDone = (form: boolean, { approved_version: version, auth_mode: access }: OfHandler, isNew: boolean): string => {
  const done = isNew ? WORDS[form ? "form" : "endpoint"].done : "Saved";
  return version ? `${done}. Version ${sayCount(version)} is approved for ${forWhom(access as AddressDraft["access"])}` : done;
};

const standOf = ({ data, isError, refetch }: ReturnType<typeof useOpenToAll>, version: number, newest: number, isNew: boolean): Stand =>
  ({ approved: data?.approved, version, newest, isNew, onRetry: isError ? () => void refetch() : undefined });

const whyNotYet = (stand?: Stand) => (stand && stand.approved === undefined ? "It is not known yet which version is approved." : undefined);

function useAddress({ one, of, now, onClose }: FormProps, form: boolean) {
  // What its address answers with: the release of an application can hold an older version than the newest one.
  const served = of.endpoint?.runs_version ?? one.row.version;
  const openTo = useOpenToAll(one.id, one.row.version, served, form);
  const approvalChanged = useOpenToAllChanged(one.id);
  const read = useReadVersion(one.id, served);
  const encrypted = useEncrypted(one, form);
  const [start] = useState(() => startOf(form, of, now));
  const [d, setD] = useState(start);
  const saving = useSaveHandler({
    automation: one.id, now, parts: SAID, onClose,
    onTheirs: (theirs) => setD(startOf(form, of, theirs)),
    onNewer: read.caught,
    say: (saved) => { void approvalChanged(); return sayDone(form, saved, !now); },
  });
  // Whoever is not signed in here gets the version of a form that an administrator approved.
  const stand = form && one.admin && d.access !== "authenticated" ? standOf(openTo, read.version, one.row.version, !now) : undefined;
  const send = () => { if (isReady(d, form, !now)) saving.save({ ...(!now && { kind: "endpoint" as const }), ...settingsOf(d, form, !now, encrypted.length > 0), ...(stand?.approved === 0 && { version: stand.version }) }); };
  const set = (change: Partial<AddressDraft>) => setD((was) => ({ ...was, ...change }));
  return { d, set, dirty: d !== start, encrypted, send, saving, read, stand, approved: openTo.data ? openTo.data.approved || openTo.data.ahead : 0 };
}

interface PartProps extends DraftProps, Pick<FormProps, "one" | "of" | "now"> {
  encrypted: string[];
}

const titleOf = (form: boolean, isNew: boolean) => {
  const { add, change, send } = WORDS[form ? "form" : "endpoint"];
  return isNew ? { title: add, send } : { title: change, send: "Save" };
};

/** What only a form is asked. */
const OfForm = ({ d, set, one, of, now, encrypted }: PartProps) => (
  <>
    <KeptIn d={d} set={set} of={of} now={now} />
    {encrypted.length > 0 && <Readers d={d} set={set} automation={one.id} names={encrypted} />}
  </>
);

function NameField({ d, set, one, of, now, form, taken }: Omit<PartProps, "encrypted"> & { form: boolean; taken: boolean }) {
  return (
    <>
      <AddressField prefix={form ? "/forms/" : "/endpoints/"} automation={one.id} was={now?.endpoint} suggested={now ? undefined : of.endpoint?.name} value={d.name} onChange={(name) => set({ name })} error={taken ? `“${slugOf(d.name)}” was taken a moment ago. Choose another address.` : undefined} />
      <OldAddress was={now?.endpoint} name={d.name} form={form} />
    </>
  );
}

export function AddressForm(props: FormProps) {
  const { one, of, type, now, onClose } = props;
  const form = type === "form";
  const { d, set, dirty, encrypted, send, saving, read, stand, approved } = useAddress(props, form);
  const rights = rightsOf(one, of, form, approved, now);
  const taken = isTaken(saving.failure);
  return (
    <HandlerWindow one={one} type={type} now={now} {...titleOf(form, !now)} dirty={dirty} busy={saving.busy} reason={whyNotYet(stand)} failure={sayFailure(saving.failure, taken, read.newer)} clash={saving.clash} onClose={onClose} onSave={send}>
      <Lead one={one} form={form} isNew={!now} />
      <NameField d={d} set={set} one={one} of={of} now={now} form={form} taken={taken} />
      {!form && <Answers d={d} set={set} of={of} />}
      <AccessFields d={d} set={set} rights={rights} automation={one.id} stand={stand} />
      {read.newer && <SavedSince id={one.id} newer={read.newer} />}
      {form && <OfForm d={d} set={set} one={one} of={of} now={now} encrypted={encrypted} />}
      <Websites d={d} set={set} form={form} />
      {!form && d.answers === "page" && <Uses d={d} set={set} />}
      <Limits d={d} set={set} form={form} />
    </HandlerWindow>
  );
}
