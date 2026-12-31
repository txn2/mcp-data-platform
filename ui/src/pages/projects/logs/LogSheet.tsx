import { useRef } from "react";

import { useLogs, type LoggedOn, type LogEntry } from "@/api/portal/hooks/logs";
import { nameOf, sayValues, TARGET_WORDS } from "@/components/logs/logWords";
import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Loading, NotLoaded, Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { SheetButtons } from "../parts";
import { usePeople } from "../work/usePeople";
import { nearDay } from "../work/workWords";
import { EntryFields } from "./EntryFields";
import { targetItem, targetKey, useTargets, type Target } from "./targets";
import { useEntryForm, type EntryForm, type EntryStart } from "./useEntryForm";

/** Records an entry, or changes one (#3712). `project` is where it looks for what to record on; without it, in every project. */
export function LogSheet({ start, project, onClose }: { start: EntryStart; project?: string; onClose: () => void }) {
  const form = useEntryForm(start, onClose);
  const { on, here, busy } = form;
  const changes = start.entry !== undefined;
  const ready = here.data !== undefined && (changes || form.log !== undefined);
  return (
    <>
      <Sheet
        open
        onClose={onClose}
        title={changes ? "Change entry" : "Add entry"}
        dirty={form.touched}
        busy={busy}
        onSubmit={form.save}
        failure={form.failure}
        footer={<SheetButtons busy={busy} onClose={onClose} disabled={on !== undefined && !ready}>Save</SheetButtons>}
      >
        {!changes && form.offered.length > 0 && <ListField label="Logbook" required value={form.key} onChange={(log) => form.set({ log })} options={form.offered.map((l) => ({ value: l.key, label: l.label }))} />}
        {ready ? <Filled form={form} project={project} /> : <><OnField form={form} project={project} /><NotReady form={form} /></>}
      </Sheet>
      {form.twins.length > 0 && <Twice entries={form.twins} busy={busy} onAgain={form.again} onBack={form.dropTwins} />}
    </>
  );
}

function Filled({ form, project }: { form: EntryForm; project?: string }) {
  return (
    <EntryFields
      on={<OnField form={form} project={project} />}
      fields={form.fields} draft={form.draft} onField={form.setField} refused={form.refused}
      day={form.day} closed={form.here.data?.closed?.[form.key ?? ""]} onDay={(day) => form.set({ day })} note={form.note} onNote={(note) => form.set({ note })}
      person={<PersonField form={form} project={form.on?.project.id ?? ""} />}
    />
  );
}

/** What it is recorded on. */
function OnField({ form: { on, set }, project }: { form: EntryForm; project?: string }) {
  const { source, find } = useTargets(useLogs(), project);
  const choose = (key: string | null) => {
    const found = key ? find(key) : undefined;
    if (found) set({ on: found });
  };
  return <PickOneField label="Work item, epic or project" required missing="Select what the entry is about." source={source} known={on ? [targetItem(on)] : []} value={on ? targetKey(on) : null} onChange={choose} />;
}

function PersonField({ form, project }: { form: EntryForm; project: string }) {
  const { people, source, me } = usePeople(project);
  const mine = { id: me, name: people.find((p) => p.email.toLowerCase() === me)?.name || me, email: me, detail: "You" };
  const known = [...(form.known ? [form.known] : []), mine];
  return (
    <PickOneField
      label="Person" required missing="Select a person." source={source} known={known} value={form.who} onChange={(who) => form.set({ person: who ?? "" })}
      reason={form.forOthers ? undefined : "Leads can record entries for others."} error={form.refused?.field === "person" ? form.refused.text : undefined}
    />
  );
}

/** Why nothing can be filled in yet, or at all. */
function NotReady({ form: { on, here } }: { form: EntryForm }) {
  if (!on) return null;
  if (here.isError) return <NotLoaded small what="The logbooks of this project" onRetry={() => void here.refetch()} />;
  if (!here.data) return <Loading label="Loading the logbooks" />;
  return <Note>{sayClosed(here.data, on)}</Note>;
}

const sayClosed = (here: LoggedOn, { kind }: Target) =>
  here.archived ? `This ${TARGET_WORDS[kind].one} is archived. Restore it to record entries.` : `You cannot record entries on this ${TARGET_WORDS[kind].one}. Its project has no logbook for it, or you can only view the project.`;

/** Asked where the same entry is there already. */
function Twice({ entries, busy, onAgain, onBack }: { entries: LogEntry[]; busy: boolean; onAgain: () => void; onBack: () => void }) {
  const back = useRef<HTMLButtonElement>(null);
  const [e] = entries;
  return (
    <Sheet
      open kind="question" safe={back} onClose={onBack} busy={busy} title="Record it again?"
      footer={<><Button ref={back} type="button" variant="outline" onClick={onBack}>Keep editing</Button><Button type="button" busy={busy && "Saving…"} onClick={onAgain}>Record again</Button></>}
    >
      <p>The same entry is already recorded: {nameOf(e!.person)}, {nearDay(e!.day)}, {sayValues(e!.values)}.</p>
    </Sheet>
  );
}
