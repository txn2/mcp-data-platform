import { useState } from "react";

import { questionOf, useMakeView, useViewsOfAssets } from "@/api/portal/hooks/viewList";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import type { ListState } from "@/lib/list";
import { toast } from "@/lib/toast";
import { quoted } from "../parts/words";

const TAKEN = "You already have a view with this name.";

/** Keeps the search, filters and order of the list under a name. */
export function SaveViewSheet({ state, says, onClose, onSaved }: { state: ListState; /** What the list is narrowed to, in words. */ says: string; onClose: () => void; onSaved: (id: string) => void }) {
  const [name, setName] = useState("");
  const [purpose, setPurpose] = useState("");
  const { data: every = [] } = useViewsOfAssets();
  const make = useMakeView();
  const taken = (text: string) => every.some((v) => v.mine && v.name.toLowerCase() === text.trim().toLowerCase());
  const save = () => make.mutate({ name: name.trim(), description: purpose.trim(), list: questionOf(state), layout: state.layout === "pictures" ? "grid" : "table" }, {
    onSuccess: (v) => {
      toast({ text: `View ${quoted(v.name)} saved.` });
      onSaved(v.id);
    },
  });
  return (
    <Sheet
      open
      onClose={onClose}
      kind="small"
      title="Save view"
      about="A view saves the search, filters and sort order of this list."
      dirty={name !== "" || purpose !== ""}
      busy={make.isPending}
      failure={make.error && <Note tone="error">The view could not be saved. {make.error.message}</Note>}
      onSubmit={save}
      footer={<><Button type="button" variant="outline" disabled={make.isPending} onClick={onClose}>Cancel</Button><Button type="submit" busy={make.isPending && "Saving…"}>Save view</Button></>}
    >
      {says && <p className="text-muted-foreground">Saved with this view: {says}.</p>}
      <TextField label="Name" required max={200} missing="Enter a name for the view." check={(v) => (taken(v) ? TAKEN : "")} value={name} onChange={setName} />
      <TextAreaField label="Description" rows={2} max={2000} help="The view is visible only to you until you share it on the Views tab." value={purpose} onChange={setPurpose} />
    </Sheet>
  );
}
