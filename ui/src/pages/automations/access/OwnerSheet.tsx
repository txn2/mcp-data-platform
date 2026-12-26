import { useState } from "react";

import { changeOwner } from "@/api/automations/access";
import { useAutomationsChanged } from "@/api/automations/list";
import { useOverview, useWork } from "@/api/automations/one";
import { toastWithUndo } from "@/api/changes";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem } from "@/lib/picker";
import { usePeopleSource } from "@/lib/pickerPeople";
import { plural } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import type { One } from "../page/useOne";
import { inText, titleOf, whyNot } from "../words";

type Files = "move" | "keep";

/** What is different when somebody else has it. */
function Effects({ one: { row, nameOf }, name, me }: { one: One; name: string; me: boolean }) {
  const lines = [
    `${me ? "You" : name} can change it${row.library ? "" : ", run it and see all its runs"}.`,
    row.owner && `${nameOf(row.owner)} can no longer change it, unless they are an administrator.`,
    row.library ? "Automations that use it are not affected." : `From now on it runs with your access${me ? "." : `, until ${name} saves it. Then it runs with theirs.`}`,
    !row.library && "Its schedules, forms and everything else that starts it stay as they are.",
  ].filter(Boolean);
  return <div className="rounded-md border px-3 py-2"><p className="font-semibold">What changes</p><ul className="list-disc pl-5 wrap-anywhere">{lines.map((l) => <li key={String(l)}>{l}</li>)}</ul></div>;
}

function useHandOver({ one: { id, row }, onClose }: { one: One; onClose: () => void }) {
  const [person, setPerson] = useState<PickItem | null>(null);
  const [files, setFiles] = useState<Files>("move");
  const count = useOverview(id).data?.file_count ?? 0;
  const my = useAuthStore((s) => s.user?.email)?.toLowerCase();
  const work = useWork();
  const after = useAutomationsChanged();
  const me = person?.id === my;
  const outputs = count > 0 ? files : undefined;
  const send = () => {
    if (!person) return;
    work.mutate(async () => {
      await changeOwner(id, person.email ?? person.id, outputs);
      onClose();
      toastWithUndo(`${me ? "You are" : `${person.name} is`} the owner now`, row.owner ? () => changeOwner(id, row.owner, outputs) : undefined, after);
    });
  };
  return { person, setPerson, files, setFiles, count, me, work, send };
}

type HandOver = ReturnType<typeof useHandOver>;

/** Whether what its runs made goes to the new owner too. */
function FilesToo({ one: { row, nameOf }, person, over: { count, files, setFiles, me } }: { one: One; person: PickItem; over: HandOver }) {
  if (count === 0) return null;
  return (
    <RadioField
      label={`Files that its runs made: ${plural(count, "file")}`}
      value={files}
      onChange={setFiles}
      options={[
        { value: "move", label: `Give them to ${me ? "me" : person.name} too`, help: `${me ? "You" : person.name} can then open, share and delete them.` },
        { value: "keep", label: row.owner ? `Leave them with ${inText(nameOf(row.owner))}` : "Leave them without an owner", help: "Each run still writes new versions into them." },
      ]}
    />
  );
}

/** Hands an automation to somebody else. For administrators. */
export function OwnerSheet({ one, onClose }: { one: One; onClose: () => void }) {
  const { row } = one;
  const over = useHandOver({ one, onClose });
  const { person, work } = over;
  const people = usePeopleSource();
  const source = { ...people, items: people.items?.map((p) => (p.id === row.owner.toLowerCase() ? { ...p, reason: "Current owner" } : p)) };
  const busy = work.isPending;
  const title = row.owner ? "Change owner" : "Select an owner";
  return (
    <Sheet
      open
      kind="small"
      title={title}
      about={titleOf(row)}
      dirty={person !== null}
      busy={busy}
      onClose={onClose}
      onSubmit={over.send}
      failure={work.isError && <Note tone="error" title="The owner was not changed">{whyNot(work.error)}</Note>}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Changing…"}>{title}</Button></>}
    >
      <PickOneField label="New owner" required missing="Select a person." help="People who have signed in at least once." source={source} known={person ? [person] : []} value={person?.id ?? null} onChange={(_, item) => over.setPerson(item)} />
      {person && <><Effects one={one} name={person.name} me={over.me} /><FilesToo one={one} person={person} over={over} /></>}
    </Sheet>
  );
}
