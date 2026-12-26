import { useState } from "react";

import { toastWithUndo } from "@/api/changes";
import { useAutomationsChanged } from "@/api/automations/list";
import { saveOverlap, type Overlap } from "@/api/automations/run";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { DocumentCard } from "@/components/ui/document-parts";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import type { One } from "../page/useOne";
import { titleOf, whyNot } from "../words";

const CHOICES: { value: Overlap; label: string; help: string }[] = [
  { value: "off", label: "Both run at the same time", help: "Two runs that keep memory can disturb each other: only the first one can save it, and the other one fails at the end." },
  { value: "refuse", label: "The new run is skipped", help: "It is in the list as “Skipped”. If a person starts it by hand, the portal refuses and names the run that is still going." },
  { value: "queue", label: "The new run waits", help: "It starts when the other run has ended. Runs start in the order in which they were asked for." },
];

const chosen = (one: One): Overlap => one.full.contract.exclusive ?? "off";

/** What happens to a run that starts while another one is still going. */
export function OverlapSheet({ one, onClose }: { one: One; onClose: () => void }) {
  const was = chosen(one);
  const after = useAutomationsChanged();
  const [now, setNow] = useState<Overlap>(was);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState("");
  const save = async () => {
    setBusy(true);
    setFailed("");
    try {
      await saveOverlap(one.id, now);
    } catch (err) {
      setFailed(whyNot(err));
      setBusy(false);
      return;
    }
    after();
    toastWithUndo("Saved", () => saveOverlap(one.id, was), after);
    onClose();
  };
  return (
    <Sheet
      open
      title="If a run is still going when the next one starts"
      about={titleOf(one.row)}
      dirty={now !== was}
      busy={busy}
      onClose={onClose}
      onSubmit={() => void save()}
      failure={failed && <Note tone="error" title="The change was not saved">{failed}</Note>}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Saving…"}>Save</Button></>}
    >
      <RadioField
        label="What happens to the new run"
        value={now}
        onChange={(v) => setNow(v as Overlap)}
        options={CHOICES}
        help="A planned run is always skipped while the run before it of the same schedule is still going."
      />
    </Sheet>
  );
}

const planned: Record<Overlap, string> = {
  off: "For planned runs of one schedule this is different: a planned run is always skipped while the one before it is still going.",
  refuse: CHOICES[1]!.help,
  queue: `${CHOICES[2]!.help} A planned run is still skipped while the one before it of the same schedule is going.`,
};

export function OverlapCard({ one, onChange }: { one: One; onChange: () => void }) {
  const now = chosen(one);
  return (
    <DocumentCard title="If a run is still going when the next one starts" tools={<Button type="button" variant="ghost" aria-label="Change what happens if a run is still going" onClick={onChange}>Change…</Button>}>
      <p><b>{CHOICES.find((c) => c.value === now)!.label}.</b> {planned[now]}</p>
    </DocumentCard>
  );
}
