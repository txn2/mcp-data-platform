import { IdCard } from "lucide-react";

import type { ToolPage } from "@/api/admin/hooks/tools";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import type { Values } from "./useTrying";
import { personaRefused } from "./words";

/** Whose rights the run has, and what that means for it. */
export function RunAs({ tool, values, value, onChange }: { tool: ToolPage; values: Values; value: string | null; onChange: (persona: string | null) => void }) {
  const refused = personaRefused(tool, values);
  const items = tool.access.map((a) => ({ id: a.persona, name: a.name, icon: IdCard, detail: a.may ? "Has access to this tool" : "No access to this tool" }));
  const name = items.find((i) => i.id === value)?.name ?? value;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5 border-t pt-4">
      <PickOneField
        label="Run as"
        empty="Your own access"
        help="Choose a persona to see the result with its permissions."
        // A persona that was chosen before stays, so that it can be taken away.
        reason={value === null ? refused : undefined}
        error={value === null ? undefined : refused}
        source={{ word: ["persona", "personas"], placeholder: "Search personas", items }}
        known={items.filter((i) => i.id === value)}
        value={value}
        onChange={(id) => onChange(id)}
      />
      {value !== null && !refused && (
        <Note title={`The tool runs with the permissions of ${name}, not with yours.`}>
          <p>It can use the tools and connections of this persona, without your administrator permissions. The call is recorded with your name and this persona.</p>
          <p className="mt-2">Your projects, assets and memories, your personal sign-ins to connections and your call limit still apply.</p>
          <p className="mt-2 font-medium">Not available in this mode:</p>
          <ul className="list-disc pl-5">
            <li>Connections that use the sign-in of the caller.</li>
            <li>Changes to this portal through its built-in connection.</li>
            {tool.run_as.refused.length > 0 && <li>{tool.run_as.why}</li>}
          </ul>
        </Note>
      )}
    </div>
  );
}
