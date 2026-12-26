import { useState } from "react";
import { SheetButtons } from "../parts";

import { toastWithUndo, undoChange } from "@/api/changes";
import { useNewEpic, useWorkRefresh, type Epic } from "@/api/portal/hooks/work";
import { RadioField } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { usePeople } from "./usePeople";
import { short, TEXT_MAX, TITLE_MAX } from "./workWords";

/** Starts an epic without leaving the page (#3318). */
export function NewEpicSheet({ project, ongoing = false, said = "", onClose, onMade }: {
  project: string;
  /** Set where another ongoing epic is needed before the last one can end. */
  ongoing?: boolean;
  /** Added to the message that it was made. */
  said?: string;
  onClose: () => void;
  onMade?: (epic: Epic) => void;
}) {
  const { source } = usePeople(project);
  const [title, setTitle] = useState("");
  const [kind, setKind] = useState<"dated" | "on">(ongoing ? "on" : "dated");
  const [due, setDue] = useState("");
  const [owner, setOwner] = useState<string | null>(null);
  const [text, setText] = useState("");
  const make = useNewEpic(project);
  const refresh = useWorkRefresh();
  const send = () =>
    make.mutate({ title: title.trim(), text: text.trim() || undefined, ongoing: kind === "on", owner: owner ?? undefined, due: kind === "on" ? undefined : due || undefined }, {
      onSuccess: (made) => {
        onClose();
        toastWithUndo(`Epic “${short(title.trim(), 40)}” created${said}`, made.undo && (() => undoChange(made.undo!)), () => void refresh(project), "Epic removed");
        onMade?.(made);
      },
    });
  return (
    <Sheet
      open
      onClose={onClose}
      title="New epic"
      dirty={Boolean(title || due || text || owner)}
      busy={make.isPending}
      onSubmit={send}
      failure={make.isError && <Note tone="error" title="The epic could not be created">{make.error.message} Your entries are kept.</Note>}
      footer={<SheetButtons busy={make.isPending} doing="Creating…" onClose={onClose}>Create epic</SheetButtons>}
    >
      <p>An epic groups related work items and shows their progress.</p>
      <TextField label="Name" required missing="Enter a title, such as “Open the store”." max={TITLE_MAX} example="Open the store" value={title} onChange={setTitle} />
      <RadioField
        label="Duration"
        help="This cannot be changed later."
        value={kind}
        onChange={setKind}
        options={[{ value: "dated", label: "Fixed", help: "For work with an end, such as opening a store" }, { value: "on", label: "Ongoing", help: "For continuous work, such as repairs" }]}
        under={{ dated: <DateField label="Due date" help="Optional." value={due} onChange={setDue} /> }}
      />
      <PickOneField label="Owner" empty="You" source={source} value={owner} onChange={setOwner} />
      <TextAreaField label="Description" max={TEXT_MAX} value={text} onChange={setText} />
    </Sheet>
  );
}
