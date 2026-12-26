import * as React from "react";

import { readCatalog, useAddDescription, useDeleteDescription, useEditDescription, useReplaceDescription, type ApiDescription, type DescriptionSettings, type OneCatalog, type OperationUse } from "@/api/admin/hooks/apiCatalogs";
import { refusedField, toastWithUndo } from "@/api/changes";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { plural } from "@/lib/values";
import { sayCounts } from "./ChangeReport";
import { withStart } from "./startOfPath";
import { isRead, nextStep, useReading, WhereFields, type Reading } from "./reading";
import { sayUsers } from "./users";
import { checkAddress, everyChoices, inQuotes, sayNames } from "./words";

// Adding, changing and replacing an API description (#3458).

const DAY = "86400";

interface Draft {
  start: string;
  every: string;
  asks: "yes" | "no";
  vendor: string;
  title: string;
  summary: string;
}

const EMPTY: Draft = { start: "", every: DAY, asks: "yes", vendor: "", title: "", summary: "" };
const draftOf = (d: ApiDescription): Draft => ({
  start: d.base_path ?? "",
  every: String(d.looks?.every_seconds ?? 0),
  asks: d.looks?.ask_first ? "yes" : "no",
  vendor: d.looks?.vendor_url ?? "",
  title: d.own_title ?? "",
  summary: d.own_summary ?? "",
});

/** What a description is: some settings mean nothing for a GraphQL schema or for a file. */
interface Kind {
  graphql: boolean;
  url: boolean;
}

/** Only what applies is sent: a GraphQL schema has no paths, and a file has nothing to look at without an address. */
function settingsOf(d: Draft, { graphql, url }: Kind): DescriptionSettings {
  const every = url || d.vendor.trim() ? Number(d.every) : 0;
  if (graphql) return url ? { every_seconds: every } : {};
  return {
    title: d.title.trim(), summary: d.summary.trim(), base_path: d.start.trim(), every_seconds: every,
    ...(url ? { ask_first: d.asks === "yes" } : { vendor_url: d.vendor.trim() }),
  };
}

const PATH = /^\/[^\s?#]*$/;
const checkStart = (v: string) => (PATH.test(v.trim()) ? "" : "Enter a path that starts with / and has no spaces.");

interface FieldsProps {
  draft: Draft;
  onChange: (draft: Draft) => void;
  kind: Kind;
  /** The title in the text of the vendor, which is used when none is typed. */
  title?: string;
  example?: { method: string; path: string };
  /** How often is saved now: a time set another way stays a choice. */
  every?: number;
  refused?: { field: string; text: string };
}

const textAt = (refused: FieldsProps["refused"], field: string) => (refused?.field === field ? refused.text : undefined);

/** A schema of GraphQL has no paths, and its title and text cannot be set. */
function SchemaFields({ draft: d, onChange, every = 0 }: FieldsProps) {
  return (
    <>
      <RadioField label="Check for changes" value={d.every} onChange={(v) => onChange({ ...d, every: v })} options={everyChoices(every)} />
      <p className="text-muted-foreground">Changes to a GraphQL schema are applied automatically and cannot be listed.</p>
    </>
  );
}

function StartField({ value, onChange, example, error }: { value: string; onChange: (value: string) => void; example: FieldsProps["example"]; error?: string }) {
  const start = value.trim();
  return (
    <div className="grid gap-1.5">
      <TextField label="Path prefix" code max={200} example="/v2" help="Needed only if the prefix is missing or wrong in the description. It is added to the end of the connection’s URL." value={value} onChange={onChange} check={checkStart} error={error} />
      {start && checkStart(start) === "" && <p className="text-muted-foreground wrap-anywhere">For example <code className="font-mono text-code">{withStart(start, example)}</code></p>}
    </div>
  );
}

function SettingsFields(props: FieldsProps) {
  const { draft: d, onChange, kind, title, example, every = 0, refused } = props;
  if (kind.graphql) return kind.url ? <SchemaFields {...props} /> : null;
  const set = (more: Partial<Draft>) => onChange({ ...d, ...more });
  const error = (field: string) => textAt(refused, field);
  const looks = kind.url || d.vendor.trim() !== "";
  return (
    <>
      <StartField value={d.start} onChange={(start) => set({ start })} example={example} error={error("base_path")} />
      {!kind.url && <TextField label="Provider’s URL" max={2000} example="https://api.example.com/openapi.yaml" help="If you enter a URL, you are notified about changes there. The description here is not changed." value={d.vendor} onChange={(vendor) => set({ vendor })} check={checkAddress} error={error("vendor_url")} />}
      {looks && <RadioField label="Check for changes" value={d.every} onChange={(v) => set({ every: v })} options={everyChoices(every)} />}
      {kind.url && d.every !== "0" && (
        <RadioField label="When a change is found" value={d.asks} onChange={(asks) => set({ asks })} options={[{ value: "yes", label: "Review before applying", help: "Connections use the current description until you decide." }, { value: "no", label: "Apply automatically", help: "The changes are listed in the change history." }]} />
      )}
          <TextField label="Title" max={200} help={title && `Default: ${title.slice(0, 80)}.`} value={d.title} onChange={(v) => set({ title: v })} error={error("title")} />
          <TextAreaField label="Description" max={2000} help="People and assistants see the title and the description when they search for operations. Leave empty to use the provider’s text." value={d.summary} onChange={(summary) => set({ summary })} error={error("summary")} />
    </>
  );
}

const FIELDS = ["name", "base_path", "vendor_url", "title", "summary"];
function refusal(error: Error | null, what: string) {
  const field = refusedField(error);
  if (error && FIELDS.includes(field)) return { refused: { field, text: error.message } };
  return { failure: error ? `${what}: ${error.message}` : undefined };
}

const kindOf = (reading: Reading): Kind => ({ graphql: reading.found?.told.kind === "graphql", url: reading.where.how === "url" });
const nameFrom = (title = "") => title.replace(/ API$/, "").toLowerCase().replace(/[^a-z0-9_]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 64);
const NAME = /^[a-z0-9][a-z0-9_-]*$/;

/** A catalog holds one GraphQL schema at most. */
const SECOND_SCHEMA = "This catalog already has a GraphQL schema. Add this one to another catalog.";
const hasSchema = (catalog: OneCatalog, but?: string) => catalog.api_descriptions.some((d) => d.format === "graphql" && d.name !== but);

function sayAdded(made: ApiDescription, { connections: users }: OneCatalog): string {
  const more = users.length ? ` ${sayNames(users.map((c) => c.name))} ${users.length === 1 ? "offers" : "offer"} ${plural(made.operations, "more operation")} now.` : "";
  return `${inQuotes(made.title)} was added.${more}`;
}

const Buttons = ({ onClose, busy, reason, children }: { onClose: () => void; busy: string | false; reason?: string; children: React.ReactNode }) => (
  <><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" reason={reason} busy={busy}>{children}</Button></>
);

const sayBusy = (saving: string | false, { reading }: Reading) => saving || (reading && "Reading…");
const READ = "Read description";

/** Adds a description. Its name is asked only when the catalog has another one. */
export function AddDescription({ catalog, onClose, onAdded }: { catalog: OneCatalog; onClose: () => void; onAdded: (name: string) => void }) {
  const reading = useReading({ catalog: catalog.id });
  const [draft, setDraft] = React.useState(EMPTY);
  const [name, setName] = React.useState("");
  const add = useAddDescription(catalog.id);
  const remove = useDeleteDescription(catalog.id);
  const several = catalog.descriptions > 0;
  const { refused, failure } = refusal(add.error, "The API description could not be added");
  const clear = () => { if (add.isError) add.reset(); };
  const checkName = (v: string) => {
    if (!NAME.test(v.trim())) return "Use lowercase letters, digits, hyphens and underscores.";
    return catalog.api_descriptions.some((d) => d.name === v.trim()) ? `This catalog already has a description named ${inQuotes(v.trim())}. Enter another name.` : "";
  };
  const read = () => reading.start((told) => {
    if (told.kind === "graphql" && hasSchema(catalog)) reading.refuse(SECOND_SCHEMA);
    if (several && !name) setName(nameFrom(told.title));
  });
  const kind = kindOf(reading);
  const save = () => add.mutate({ ...reading.found!.source, ...settingsOf(draft, kind), ...(several && { name: name.trim() }) }, {
    onSuccess: (now) => {
      const made = now.api_descriptions.find((d) => !catalog.api_descriptions.some((was) => was.name === d.name));
      if (made) toastWithUndo(sayAdded(made, catalog), () => remove.mutateAsync(made.name), () => undefined);
      onAdded(made?.name ?? "");
    },
  });
  const ready = isRead(reading) && !reading.error;
  return (
    <Sheet
      open
      title="Add API description"
      onClose={onClose}
      dirty={reading.typed || draft !== EMPTY || name !== ""}
      busy={add.isPending}
      onSubmit={() => (ready ? save() : void read())}
      failure={failure ?? reading.failure}
      footer={<Buttons onClose={onClose} busy={sayBusy(add.isPending && "Adding…", reading)}>{ready ? nextStep(reading, "Add") : READ}</Buttons>}
    >
      <WhereFields reading={reading} />
      {ready && (
        <>
          {several && <TextField label="Name" required code max={64} missing="Enter a name." help="Identifies the description within this catalog, for people and assistants. The name cannot be changed later." value={name} onChange={(v) => { setName(v); clear(); }} check={checkName} error={textAt(refused, "name")} />}
          <SettingsFields draft={draft} onChange={(d) => { setDraft(d); clear(); }} kind={kind} title={reading.found!.told.title} example={reading.found!.told.example} refused={refused} />
        </>
      )}
    </Sheet>
  );
}

const LABELS: [keyof Draft, string][] = [["start", "Path prefix"], ["every", "Check for changes"], ["asks", "When a change is found"], ["vendor", "Provider’s URL"], ["title", "Title"], ["summary", "Description"]];
const sayDraft = (d: Draft, key: keyof Draft) => {
  if (key === "every") return everyChoices(Number(d.every)).find((e) => e.value === d.every)!.label;
  if (key === "asks") return d.asks === "yes" ? "Review before applying" : "Apply automatically";
  return d[key] || "Empty";
};

/** The settings of a description. Its text is replaced in another form. */
export function EditDescription({ catalog, description, onClose }: { catalog: OneCatalog; description: ApiDescription; onClose: () => void }) {
  const [draft, setDraft] = React.useState(() => draftOf(description));
  const edit = useEditDescription(catalog.id);
  const first = useSavedFirst({
    start: { d: description, version: description.revision },
    read: async () => {
      const now = (await readCatalog(catalog.id)).api_descriptions.find((d) => d.name === description.name) ?? description;
      return { d: now, version: now.revision };
    },
    differ: ({ d: was }, { d: now }) => {
      const [a, b] = [draftOf(was), draftOf(now)];
      return LABELS.filter(([k]) => a[k] !== b[k]).map(([k, label]) => ({ label, theirs: sayDraft(b, k) }));
    },
    onTheirs: ({ d }) => setDraft(draftOf(d)),
  });
  const kind: Kind = { graphql: description.format === "graphql", url: description.source === "url" };
  const dirty = JSON.stringify(settingsOf(draft, kind)) !== JSON.stringify(settingsOf(draftOf(first.based.d), kind));
  const { refused, failure } = refusal(edit.error, "The changes could not be saved");
  const save = () => {
    if (!dirty) return onClose();
    return edit.mutate({ description: first.based.d, settings: settingsOf(draft, kind) }, { onSuccess: onClose, onError: (e) => void first.caught(e).then((clash) => clash && edit.reset()) });
  };
  return (
    <Sheet
      open
      title="Edit API description"
      about={catalog.descriptions > 1 ? description.title : undefined}
      onClose={onClose}
      dirty={dirty}
      busy={edit.isPending}
      onSubmit={save}
      failure={first.note ?? failure}
      footer={<Buttons onClose={onClose} reason={first.note ? "Choose which values to keep first." : undefined} busy={edit.isPending && "Saving…"}>Save</Buttons>}
    >
      <SettingsFields draft={draft} onChange={(d) => { setDraft(d); if (edit.isError) edit.reset(); }} kind={kind} title={description.says.title} example={description.says.example} every={description.looks?.every_seconds} refused={refused} />
    </Sheet>
  );
}

function sayUse(used: number, users: OperationUse[]): string {
  if (used === 0) return "The removed and changed operations are not used in this portal.";
  const is = used === 1 ? "is" : "are";
  return `${plural(used, "operation")} that ${is} removed or changed ${is} used here${users.length ? `, by ${sayUsers(users)}` : ""}.`;
}

/** What would be different, and what in the portal uses it, before it is done. */
function Compared({ reading, was }: { reading: Reading; was: ApiDescription }) {
  const told = reading.found?.told;
  if (!told) return null;
  const { difference: diff } = told;
  if (!diff) return <Note title="These two formats cannot be compared.">The new description has {plural(told.operations, "operation")}, the current one has {plural(was.operations, "operation")}.</Note>;
  const counts = sayCounts(diff);
  if (!counts) return <Note title="The operations are the same as in the current description." />;
  const used = diff.used_operations ?? 0;
  return <Note tone={used ? "warn" : "plain"} title={`Compared with the current description: ${counts}.`}>{sayUse(used, diff.used_by ?? [])}</Note>;
}

/** Another text in place of the one in use. */
export function ReplaceDescription({ catalog, description, onClose }: { catalog: OneCatalog; description: ApiDescription; onClose: () => void }) {
  const reading = useReading({ catalog: catalog.id, spec: description.name });
  const replace = useReplaceDescription(catalog.id, (d) => `${inQuotes(d.title)} was replaced.${d.waiting ? " The change waiting for review was discarded." : ""}`);
  const read = () => reading.start((told) => {
    if (told.kind === "graphql" && hasSchema(catalog, description.name)) reading.refuse(SECOND_SCHEMA);
  });
  const ready = isRead(reading) && !reading.error;
  return (
    <Sheet
      open
      title="Replace API description"
      about={description.title}
      onClose={onClose}
      dirty={reading.typed}
      busy={replace.isPending}
      onSubmit={() => (ready ? replace.mutate({ description, source: reading.found!.source }, { onSuccess: onClose }) : void read())}
      failure={(replace.error && `The description could not be replaced: ${replace.error.message}`) ?? reading.failure}
      footer={<Buttons onClose={onClose} busy={sayBusy(replace.isPending && "Replacing…", reading)}>{ready ? "Replace" : READ}</Buttons>}
    >
      <WhereFields reading={reading} />
      {ready && <Compared reading={reading} was={description} />}
      <p className="text-muted-foreground">Connections use the new description immediately.</p>
    </Sheet>
  );
}
