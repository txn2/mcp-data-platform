import { useState } from "react";

import { SwitchField } from "@/components/ui/choice-field";
import { CodeBlock } from "@/components/ui/code";
import { Rows } from "@/components/ui/rows";
import { TextField } from "@/components/ui/text-field";
import { SCOPE, SCOPES_MOST, TEXT_MOST, type Draft } from "./signInDraft";

const EXAMPLE = `{
  "sub": "248289761001",
  "email": "lee@example.com",
  "name": "Lee Wong",
  "groups": ["stores"]
}`;

/** What most people never change: which information is asked for, and what its fields are called. */
export function SpecialistFields({ draft, put }: { draft: Draft; put: (next: Partial<Draft>) => void }) {
  const [open, setOpen] = useState(false);
  const field = (label: string, key: "claim_subject" | "claim_email" | "claim_name" | "claim_roles", help: string, required = true) => (
    <TextField label={label} required={required} max={TEXT_MOST} value={draft[key] ?? ""} onChange={(value) => put({ [key]: value })} help={help} />
  );
  return (
    <>
      <SwitchField label="Show settings for specialists" value={open} onChange={setOpen} help="Most sign-in services work without changes here." />
      {open && (
        <div role="group" aria-label="Settings for specialists" className="grid grid-cols-[minmax(0,1fr)] gap-3">
          <Rows label="Information to ask for" one="item" columns={SCOPE} rows={draft.scopes} onChange={(scopes) => put({ scopes })} max={SCOPES_MOST} pasteHelp="They are often called “scopes”" />
          <CodeBlock title="Example of what a sign-in service answers" text={EXAMPLE} language="JSON" />
          {field("Field with the ID", "claim_subject", "In the example: sub")}
          {field("Field with the email address", "claim_email", "In the example: email")}
          {field("Field with the name", "claim_name", "In the example: name")}
          {field("Field with the roles", "claim_roles", "In the example: groups. Leave it empty if the application uses no roles.", false)}
        </div>
      )}
    </>
  );
}
