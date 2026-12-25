import { useState } from "react";

import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { sayCount } from "@/lib/values";
import type { One } from "../page/useOne";
import { titleOf, whyNot } from "../words";
import { sayRights } from "./codeWords";
import { Differences } from "./Differences";
import type { Asked, Code } from "./useCode";

export const SUMMARY_MAX = 500;

/** The result differs from the last runs: who saves it says what is different. */
function Differs({ one, code, asked }: { one: One; code: Code; asked: Extract<Asked, { kind: "differs" }> }) {
  const [said, setSaid] = useState("");
  const summary = said.trim();
  const next = `Save as version ${sayCount(asked.base + 1)}`;
  return (
    <Sheet
      open
      title="This changes what the automation does"
      about={titleOf(one.row)}
      dirty={said !== ""}
      busy={code.saving}
      onClose={code.unask}
      onSubmit={() => { if (summary) void code.agree(summary); }}
      failure={code.saveError && !code.saving && summary ? <Note tone="error" title="It was not saved">{whyNot(code.saveError)} Your changes are still here.</Note> : undefined}
      footer={<><Button type="button" variant="outline" disabled={code.saving} onClick={code.unask}>Cancel</Button><Button type="submit" busy={code.saving && "Saving…"}>{next}</Button></>}
    >
      <p>The new code was run with the data of the last runs. Compared with version {sayCount(asked.base)}:</p>
      <Differences list={asked.differences} />
      <TextAreaField label="What will it do differently?" required missing="Write what changes." help={`People see this text under “What changed”. ${sayRights(one)}`} max={SUMMARY_MAX} rows={3} value={said} onChange={setSaid} />
    </Sheet>
  );
}

/** What is asked before a save goes on. */
export function AskSave({ one, code }: { one: One; code: Code }) {
  const { asked } = code;
  if (!asked) return null;
  if (asked.kind === "differs") return <Differs one={one} code={code} asked={asked} />;
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => { if (!open) code.unask(); }}
      title={`Save version ${sayCount(asked.base + 1)}?`}
      description={<p>The result is the same as in version {sayCount(asked.base)}. {sayRights(one)}</p>}
      confirmLabel={`Save as version ${sayCount(asked.base + 1)}`}
      busyLabel="Saving…"
      destructive={false}
      onConfirm={async () => {
        const error = await code.agree();
        if (error) throw new Error(`It was not saved. ${whyNot(error)}`);
      }}
    />
  );
}
