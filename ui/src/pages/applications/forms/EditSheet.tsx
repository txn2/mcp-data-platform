import { useState } from "react";

import { useName } from "@/api/portal/hooks/names";
import { readApplication, useEditApplication, type EditApplication } from "@/api/applications/one";
import type { Application } from "@/api/applications/types";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { usePeopleSource } from "@/lib/pickerPeople";
import type { AppPage } from "../page/asks";
import { Buttons, refusal } from "../work/buttons";

type Versioned = Application & { version: string };
const withVersion = (a: Application): Versioned => ({ ...a, version: a.version ?? "" });

interface Typed {
  description: string;
  owner: string | null;
}

/** What differs from what is saved, and nothing else. */
function changeOf({ description, owner }: Typed, based: Versioned, admin: boolean): EditApplication {
  const text = description.trim();
  return { ...(text === based.description ? {} : { description: text }), ...(admin && owner && owner !== based.owner_email ? { owner_email: owner } : {}) };
}

/** What the application does, and who may change it (#3369). */
export function EditSheet({ detail, admin, onClose }: AppPage & { onClose: () => void }) {
  const start = withVersion(detail.application);
  const [description, setDescription] = useState(start.description);
  const [owner, setOwner] = useState<string | null>(start.owner_email);
  const ownerName = useName(start.owner_email);
  const people = usePeopleSource({}, { confirmedOnly: true });
  const first = useSavedFirst({
    start,
    read: () => readApplication(start.id).then(withVersion),
    differ: (was, theirs) => [
      ...(was.description === theirs.description ? [] : [{ label: "Description", theirs: theirs.description || "None" }]),
      ...(was.owner_email === theirs.owner_email ? [] : [{ label: "Owner", theirs: theirs.owner_email }]),
    ],
    onTheirs: (theirs) => { setDescription(theirs.description); setOwner(theirs.owner_email); },
  });
  const edit = useEditApplication(first.based);
  const change = changeOf({ description, owner }, first.based, admin);
  const dirty = Object.keys(change).length > 0;
  const save = () => {
    if (!dirty) return onClose();
    return edit.mutate({ change }, { onSuccess: onClose, onError: (e) => void first.caught(e).then((clash) => clash && edit.reset()) });
  };
  return (
    <Sheet
      open
      title={admin ? "Edit description and owner" : "Edit description"}
      about={start.name}
      onClose={onClose}
      dirty={dirty}
      busy={edit.isPending}
      onSubmit={save}
      failure={first.note ?? refusal("The changes were not saved.", edit.error)}
      footer={<Buttons onClose={onClose} act="Save" busy={edit.isPending} reason={first.note ? "Choose first which values to keep." : undefined} />}
    >
      <TextAreaField label="Description" rows={4} max={2_000} value={description} onChange={setDescription} help="Say what the application does. People see the description in the list and in search results." />
      {admin && <PickOneField label="Owner" required source={people} known={[{ id: start.owner_email, name: ownerName ?? start.owner_email, email: start.owner_email }]} missing="Choose an owner." value={owner} onChange={(next) => setOwner(next)} help="The owner can change the parts, variables and secrets." />}
    </Sheet>
  );
}
