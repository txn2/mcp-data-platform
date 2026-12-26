import { useState } from "react";

import { ApiError } from "@/api/portal/client";
import { useCreateMyAPIKey, type MyAPIKeyCreated } from "@/api/portal/hooks/apiKeys";
import { ListField } from "@/components/ui/choice-field";
import { SheetButtons } from "@/components/ui/sheet-buttons";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { sayDate } from "@/lib/values";

const LONGEST = 60;
const HOUR_MS = 3_600_000;
const NO_END = "none";
const TAKEN = "You already have a key with this name. Choose another name.";

/** Hours, or no end. */
const LASTS = [
  { value: "24", label: "24 hours" },
  { value: "168", label: "7 days" },
  { value: "720", label: "30 days" },
  { value: "2160", label: "90 days" },
  { value: "8760", label: "1 year" },
  { value: NO_END, label: "No expiration" },
] as const;
type Lasts = (typeof LASTS)[number]["value"];

function wrongName(name: string) {
  if (/[:/\\]/.test(name)) return "A name cannot have : / or \\.";
  return /^\.{1,2}$/.test(name.trim()) ? "Use at least one letter or number." : "";
}

function endText(lasts: Lasts) {
  if (lasts === NO_END) return "The key stays valid until you revoke it. An expiration date is safer.";
  return `Expires on ${sayDate(new Date(Date.now() + Number(lasts) * HOUR_MS))}. After that, the program needs a new key.`;
}

const isTaken = (error: Error | null) => error instanceof ApiError && error.status === 409 && /named/.test(error.message);

/** Makes a key that works as the person who makes it. */
export function MakeKey({ onClose, onMade }: { onClose: () => void; onMade: (key: MyAPIKeyCreated) => void }) {
  const [name, setName] = useState("");
  const [lasts, setLasts] = useState<Lasts>("2160");
  const create = useCreateMyAPIKey();
  const taken = isTaken(create.error);
  const send = () => create.mutate({ name: name.trim(), ...(lasts !== NO_END && { expires_in: `${lasts}h` }) }, { onSuccess: onMade });
  return (
    <Sheet
      open
      kind="small"
      title="New API key"
      onClose={onClose}
      dirty={name !== ""}
      busy={create.isPending}
      onSubmit={send}
      failure={create.error && !taken ? `The key could not be created: ${create.error.message}` : undefined}
      footer={<SheetButtons busy={create.isPending} doing="Creating…" onClose={onClose}>Create key</SheetButtons>}
    >
      <TextField
        label="Name"
        required
        max={LONGEST}
        example="Spreadsheet on my laptop"
        missing="Enter a name."
        help="Use the name of the program, so that you can identify the key later."
        check={wrongName}
        error={taken ? TAKEN : undefined}
        value={name}
        onChange={(v) => {
          setName(v);
          if (create.isError) create.reset();
        }}
      />
      <ListField label="Expiration" required options={[...LASTS]} value={lasts} onChange={setLasts} help={endText(lasts)} />
    </Sheet>
  );
}
