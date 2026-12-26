import { useState } from "react";

import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { quoted } from "../parts/words";
import { keyOf, LONGEST_VALUE, type Helps } from "./values";

const HELP = "Use a short name. Spaces are replaced with _.";
const NOTHING = "Use at least one letter or number.";

/** Asks for the name of a value. One the text has already is put in once more. */
export function InsertSheet({ known, onClose, onInsert }: { known: string[]; onClose: () => void; onInsert: (name: string, help?: Helps[string]) => void }) {
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [required, setRequired] = useState(true);
  const key = keyOf(name);
  const again = known.includes(key);
  const insert = () => {
    onInsert(key, again ? undefined : { description: description.trim(), required });
    onClose();
  };
  return (
    <Sheet open kind="small" title="Insert value" onClose={onClose} dirty={false} onSubmit={insert} footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">Insert</Button></>}>
      <TextField label="Name" required missing="Enter a name." max={LONGEST_VALUE} example="district" help={HELP} value={name} onChange={setName} check={() => (key ? "" : NOTHING)} />
      {!again && <TextField label="Description" max={500} example="Name of the district" value={description} onChange={setDescription} />}
      {!again && <CheckField label="Required" value={required} onChange={setRequired} />}
    </Sheet>
  );
}

export function RenameSheet({ name: was, known, onClose, onRename }: { name: string; known: string[]; onClose: () => void; onRename: (name: string) => void }) {
  const [name, setName] = useState(was);
  const key = keyOf(name);
  const check = () => {
    if (!key) return NOTHING;
    return key !== was && known.includes(key) ? "A value with this name already exists." : "";
  };
  const rename = () => {
    if (name !== was && key !== was) onRename(key);
    onClose();
  };
  return (
    <Sheet open kind="small" title="Rename value" about={quoted(was)} onClose={onClose} dirty={name !== was} onSubmit={rename} footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">Rename</Button></>}>
      <TextField label="Name" required missing="Enter a name." max={LONGEST_VALUE} help={HELP} value={name} onChange={setName} check={check} />
    </Sheet>
  );
}
