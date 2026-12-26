import * as React from "react";

import { Button } from "./button";
import { Sheet } from "./sheet";
import { TextAreaField, TextField } from "./text-field";

/** What a section is called, and what it is for. */
export interface SectionText {
  title: string;
  description: string;
}

export interface SectionEditProps {
  open: boolean;
  /** What it has now. Left out, a new one is added. */
  now?: SectionText;
  onClose: () => void;
  /** Rejects with an Error that says why not. The sheet then stays open with what was typed. */
  onSave: (text: SectionText) => Promise<unknown>;
}

const EMPTY: SectionText = { title: "", description: "" };

/** Naming a section. It is drawn only while it is open, so it always starts from what is saved. */
export function SectionEdit(props: SectionEditProps) {
  return props.open ? <Editing {...props} /> : null;
}

function Editing({ now = EMPTY, onClose, onSave }: SectionEditProps) {
  const [text, setText] = React.useState(now);
  const [busy, setBusy] = React.useState(false);
  const [failure, setFailure] = React.useState("");
  const isNew = now === EMPTY;
  const dirty = text.title !== now.title || text.description !== now.description;
  const save = async () => {
    setBusy(true);
    setFailure("");
    try {
      await onSave({ title: text.title.trim(), description: text.description.trim() });
      onClose();
    } catch (e) {
      setFailure(e instanceof Error ? e.message : "The section could not be saved.");
      setBusy(false);
    }
  };
  return (
    <Sheet
      open
      kind="small"
      title={isNew ? "Add section" : "Edit section"}
      dirty={dirty}
      busy={busy}
      failure={failure && `The section could not be saved. ${failure}`}
      onClose={onClose}
      onSubmit={() => void save()}
      footer={<>
        <Button type="button" variant="outline" onClick={onClose}>Cancel</Button>
        <Button type="submit" busy={busy && "Saving…"}>{isNew ? "Add section" : "Save"}</Button>
      </>}
    >
      <TextField label="Name" required max={200} value={text.title} onChange={(title) => setText({ ...text, title })} />
      <TextAreaField label="Description" rows={2} max={500} value={text.description} onChange={(description) => setText({ ...text, description })} />
    </Sheet>
  );
}
