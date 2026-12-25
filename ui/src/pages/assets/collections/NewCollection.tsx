import { useState } from "react";

import { useCreateCollection } from "@/api/portal/hooks";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";

/** Names a collection before it is made. Its assets are chosen in the editor, which opens next. */
export function NewCollection({ onClose, onMade }: { onClose: () => void; onMade: (id: string) => void }) {
  const [name, setName] = useState("");
  const [purpose, setPurpose] = useState("");
  const make = useCreateCollection();
  return (
    <Sheet
      open
      onClose={onClose}
      kind="small"
      title="New collection"
      about="You add assets in the next step."
      dirty={name !== "" || purpose !== ""}
      busy={make.isPending}
      failure={make.error && !make.isPending && <Note tone="error" title="The collection was not created.">{make.error.message} Everything you typed is still here.</Note>}
      onSubmit={() => make.mutate({ name: name.trim(), description: purpose.trim() }, { onSuccess: (c) => onMade(c.id) })}
      footer={<><Button type="button" variant="outline" disabled={make.isPending} onClick={onClose}>Cancel</Button><Button type="submit" busy={make.isPending && "Creating…"}>{make.error ? "Try again" : "Create"}</Button></>}
    >
      <TextField label="Name" required max={255} missing="Type a name for the collection." value={name} onChange={setName} />
      <TextAreaField label="Purpose" rows={3} max={50_000} help="Shown at the top of the collection. You can use headings, lists and links." value={purpose} onChange={setPurpose} />
    </Sheet>
  );
}
