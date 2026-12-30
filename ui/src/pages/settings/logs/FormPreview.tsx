import { useMemo } from "react";

import { PickOneField } from "@/components/ui/picker";
import { EntryFields } from "@/pages/projects/logs/EntryFields";
import { today } from "@/pages/projects/work/workWords";
import { Beside } from "../section/Section";
import { inUse, previewOf, type LogDraft } from "./logDraft";

const nothing = () => {};
const NO_SOURCE = { word: ["item", "items"] as [string, string], placeholder: "", items: [] };

/** The form that people fill in, as the log is set up now. Nothing in it can be reached. */
export function FormPreview({ draft }: { draft: LogDraft }) {
  const fields = useMemo(() => inUse(draft).map(previewOf), [draft]);
  return (
    <Beside title="Entry form">
      <div inert className="grid grid-cols-[minmax(0,1fr)] gap-5">
        <EntryFields
          on={<PickOneField label="Work item, epic or project" required source={NO_SOURCE} value={null} onChange={nothing} />}
          fields={fields} draft={{}} onField={nothing} day={today()} onDay={nothing} note="" onNote={nothing}
          person={<PickOneField label="Person" required source={NO_SOURCE} value={null} onChange={nothing} />}
        />
      </div>
    </Beside>
  );
}
