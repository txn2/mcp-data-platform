import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { whyNot } from "../words";

const MAX = 2000;

/** Somebody has looked at a failure, and says why it failed. */
export function LookedSheet({ about, note = "", onSave, onClose }: { about: string; note?: string; onSave: (note: string) => Promise<unknown>; onClose: () => void }) {
  const [text, setText] = useState(note);
  const [saving, setSaving] = useState(false);
  const [failed, setFailed] = useState("");
  const send = async () => {
    setSaving(true);
    setFailed("");
    try {
      await onSave(text.trim());
      onClose();
    } catch (err) {
      setFailed(whyNot(err));
    } finally {
      setSaving(false);
    }
  };
  return (
    <Sheet
      open
      kind="small"
      title="Mark as looked at"
      about={about}
      dirty={text.trim() !== note.trim()}
      busy={saving}
      onClose={onClose}
      onSubmit={() => void send()}
      failure={failed && <Note tone="error" title="The note was not saved">{failed}</Note>}
      footer={<><Button type="button" variant="outline" disabled={saving} onClick={onClose}>Cancel</Button><Button type="submit" busy={saving && "Saving…"}>Mark as looked at</Button></>}
    >
      <TextAreaField
        label="Why did it fail?"
        required
        missing="Write the reason."
        max={MAX}
        help="For example: The query was too slow for the full table. The owner, administrators and the person who started the run can read this note. Do not write passwords or keys."
        value={text}
        onChange={setText}
      />
    </Sheet>
  );
}
