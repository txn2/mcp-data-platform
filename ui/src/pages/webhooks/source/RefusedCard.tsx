import { useState } from "react";

import type { Outcome, RefusedLine, SourcePage } from "@/api/admin/hooks/webhookList";
import { useRefusedOf } from "@/api/admin/hooks/webhookSource";
import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { Sheet } from "@/components/ui/sheet";
import { When } from "@/components/ui/values";
import { sayWhen } from "@/lib/values";
import { Few, Loaded } from "@/pages/connections/parts";
import { RefusedFacts, sayRun, sayUnits } from "../shared/RefusedFacts";
import { outcomeTitle } from "../words";
import { Part, Soft } from "./parts";

const FEW = 5;
const ALL = "all";

const ABOUT = {
  mail: "The newest 50 of the last 14 days. The messages are still in the mailbox and are not processed again.",
  other: "The newest 50 of the last 14 days for each reason. Repeats less than a minute apart are shown as one entry. The content is not stored.",
};

/** What a line is called: why, and for a message where it is. */
const nameOf = (line: RefusedLine, mail: boolean) => (mail ? (line.reason.split(":")[0] ?? "") : outcomeTitle(line.outcome));

function Lines({ lines, source, onOpen }: { lines: RefusedLine[]; source: SourcePage; onOpen: (line: RefusedLine) => void }) {
  const mail = source.kind === "imap";
  return (
    <Few items={lines} few={FEW} label="Rejected" idOf={(l) => l.id}>
      {(line) => (
        <li className="flex items-center gap-3 border-b py-1.5 last:border-b-0">
          <div className="min-w-0 flex-1">
            <b className="wrap-anywhere">{nameOf(line, mail)}</b>
            <div className="text-muted-foreground"><When at={line.at} />{line.count > 1 && `, ${sayUnits(line.count, source.kind)}`}</div>
          </div>
          <Button type="button" variant="link" aria-label={`Details: ${nameOf(line, mail)}, ${sayWhen(new Date(line.at))}`} onClick={() => onOpen(line)}>Details</Button>
        </li>
      )}
    </Few>
  );
}

const reasonsOf = (lines: RefusedLine[]): Outcome[] => [...new Set(lines.map((l) => l.outcome))];

function Reason({ lines, value, onChange }: { lines: RefusedLine[]; value: string; onChange: (value: string) => void }) {
  const reasons = reasonsOf(lines);
  if (reasons.length < 2) return null;
  return <ListField label="Reason" required value={value} onChange={onChange} options={[{ value: ALL, label: "All reasons" }, ...reasons.map((r) => ({ value: r, label: outcomeTitle(r) }))]} className="max-w-64" />;
}

/** What was refused in the last 14 days, each with what to do about it. */
export function RefusedCard({ source }: { source: SourcePage }) {
  const read = useRefusedOf(source.name);
  const [reason, setReason] = useState(ALL);
  const [open, setOpen] = useState<RefusedLine | null>(null);
  const mail = source.kind === "imap";
  // A mailbox that read everything has nothing to say here.
  if (mail && read.data?.items.length === 0) return null;
  return (
    <Part title={mail ? "Messages that could not be read" : "Rejected"}>
      <Loaded from={read} what="The rejected requests">
        {({ items }) => (items.length === 0 ? <p>No rejected requests in the last 14 days.</p> : (
          <>
            <Soft>{mail ? ABOUT.mail : ABOUT.other}</Soft>
            <Reason lines={items} value={reason} onChange={setReason} />
            <Lines lines={reason === ALL ? items : items.filter((l) => l.outcome === reason)} source={source} onOpen={setOpen} />
          </>
        ))}
      </Loaded>
      {open && <Sheet open kind="side" title={nameOf(open, mail)} about={`${source.name}, ${sayRun(open)}`} onClose={() => setOpen(null)}><RefusedFacts line={open} kind={source.kind} /></Sheet>}
    </Part>
  );
}
