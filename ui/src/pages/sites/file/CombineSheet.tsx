import { useState } from "react";

import { RadioField } from "@/components/ui/choice-field";
import { plural } from "@/lib/values";
import { useNameOf } from "../frame/SiteHead";
import { baseOf } from "../files/kinds";
import { FormSheet } from "../FormSheet";
import { quoted } from "../words";
import { chosen, type Choice, type Combined } from "./combine";

const Lines = ({ lines }: { lines: string[] }) =>
  lines.length ? <code className="block font-mono text-code whitespace-pre-wrap wrap-anywhere">{lines.map((l) => l.trim() || " ").join("\n")}</code> : <>Nothing. The lines were deleted.</>;

/** One choice for each place that both changed. The rest is already together. */
export function CombineSheet({ path, by, combined, onUse, onClose }: { path: string; by: string; combined: Combined; onUse: (text: string) => void; onClose: () => void }) {
  const name = useNameOf(by) || "the other person";
  const [choices, setChoices] = useState<(Choice | null)[]>(() => combined.clashes.map(() => null));
  const n = combined.clashes.length;
  const pick = (at: number, choice: Choice) => setChoices(choices.map((c, i) => (i === at ? choice : c)));
  return (
    <FormSheet title="Combine the two versions" about={`You and ${name} both changed ${quoted(baseOf(path))}.`} act="Use this text" acting="Combining…" fault="" dirty={choices.some(Boolean)} busy={false} onSubmit={() => onUse(chosen(combined, choices as Choice[]))} onClose={onClose}>
      <p>{combined.settled > 0 && `${plural(combined.settled, "other change is", "other changes are")} already combined. `}{n > 0 ? `${plural(n, "place was", "places were")} changed by both of you. Choose the text for ${n === 1 ? "it" : "each of them"}.` : "No line was changed by both of you."}</p>
      {combined.clashes.map((c, i) => (
        <RadioField key={i} label={`Line ${c.at}`} required value={choices[i] ?? null} onChange={(v: Choice) => pick(i, v)} options={[
          { value: "mine", label: "Your text", help: <Lines lines={c.mine} /> },
          { value: "theirs", label: `The text of ${name}`, help: <Lines lines={c.theirs} /> },
          { value: "both", label: "Both, yours first", help: "Both texts stay in the file." },
        ]} />
      ))}
      <p className="text-muted-foreground">You can change the text again before you save.</p>
    </FormSheet>
  );
}
