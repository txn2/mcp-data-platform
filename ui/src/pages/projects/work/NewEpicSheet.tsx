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
        toastWithUndo(`Epic “${short(title.trim(), 40)}” created${said}`, made.undo && (() => undoChange(made.undo!)), () => void refresh(project), "The epic was taken back");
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
      failure={make.isError && <Note tone="error" title="It was not created">{make.error.message} What you entered is still here.</Note>}
      footer={<SheetButtons busy={make.isPending} doing="Creating…" onClose={onClose}>Create epic</SheetButtons>}
    >
      <p>An epic groups related work items and shows their progress.</p>
      <TextField label="Name" required missing="Name what you want to reach, such as “Open the store”." max={TITLE_MAX} example="Open the store" value={title} onChange={setTitle} />
      <RadioField
        label="Does it end?"
        help="This cannot be changed later."
        value={kind}
        onChange={setKind}
        options={[{ value: "dated", label: "Has an end date", help: "For work with an end date, such as opening a store. Close the epic when the work is finished" }, { value: "on", label: "Ongoing", help: "For ongoing work, such as repairs. Archive the epic when it is no longer needed" }]}
        under={{ dated: <DateField label="When should it be done" help="You can also set it later." value={due} onChange={setDue} /> }}
      />
      <PickOneField label="Who looks after it" empty="You, if you leave it empty" source={source} value={owner} onChange={setOwner} />
      <TextAreaField label="Description" max={TEXT_MAX} value={text} onChange={setText} />
    </Sheet>
  );
}
