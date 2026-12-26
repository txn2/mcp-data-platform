import { useMemo, useState } from "react";
import { Hash } from "lucide-react";

import { readValuesInUse } from "@/api/portal/hooks/attributeWork";
import { plain } from "@/components/attributes/attributeFormat";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem, PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";

/** The address of a value: "client-project.billing-code" and what its last part says. */
function pathOf(attribute: string, last: string): string {
  const [group = "", key = ""] = attribute.split(".");
  return ["/attributes", ...[group, key, last].map(encodeURIComponent)].join("/");
}

/** Goes to the list of another value of the attribute, from those in use. */
export function ChooseValue({ attribute, noun, person, onClose, onChosen }: { attribute: string; noun: string; person: boolean; onClose: () => void; onChosen: (path: string) => void }) {
  const [value, setValue] = useState<string | null>(null);
  const source = useMemo((): PickSource => ({
    word: ["value", "values"],
    placeholder: "Search the values in use",
    whenEmpty: "No value of it is in use on anything you can open.",
    search: async (text, signal) => {
      const { items, total } = await readValuesInUse(attribute, text.trim(), signal);
      return { total, items: items.map((v): PickItem => ({ id: v.by_id || !plain(v.value) ? v.id : v.value, name: v.text, detail: [v.project, plural(v.count, "item")].filter(Boolean).join(" · "), ...(person ? { email: v.text } : { icon: Hash }) })) };
    },
  }), [attribute, person]);
  const go = () => { if (value) onChosen(pathOf(attribute, value)); };
  return (
    <Sheet open kind="small" title={`Which ${noun}?`} dirty={false} onClose={onClose} onSubmit={go} footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">Show</Button></>}>
      <PickOneField label="Values in use" required missing="Choose one." help="The number shows how many items you can open." source={source} value={value} onChange={setValue} />
    </Sheet>
  );
}
