import { useState } from "react";

import { useSaveScanSettings, type ScanSettings } from "@/api/admin/hooks/catalogScans";
import { RadioField } from "@/components/ui/choice-field";
import { DurationField } from "@/components/ui/quantity-field";
import { SmallForm } from "@/pages/knowledge/parts/sending";
import { readInterval, sayEvery, sayNext } from "../words";
import { sayStillHere } from "./LeaveOutForm";

const HOUR = 3600;
const OTHER = "other";
const USUAL = [
  { value: String(HOUR), label: "Every hour" },
  { value: String(6 * HOUR), label: "Every 6 hours" },
  { value: String(12 * HOUR), label: "Every 12 hours" },
  { value: String(24 * HOUR), label: "Once a day" },
];
const [LEAST, MOST] = [300, 30 * 24 * HOUR];

/** Changes how often every connection is scanned. */
export function HowOftenForm({ settings, onClose }: { settings: ScanSettings; onClose: () => void }) {
  const now = readInterval(settings.scan_interval);
  const usual = USUAL.some((o) => o.value === String(now));
  const [choice, setChoice] = useState(usual ? String(now) : OTHER);
  const [own, setOwn] = useState<number | null>(now);
  const save = useSaveScanSettings();
  const seconds = choice === OTHER ? own : Number(choice);
  const send = async () => {
    await save.mutateAsync({
      was: settings,
      change: { scan_interval: `${seconds}s` },
      said: (saved) => `Current schedule: scans run ${sayEvery(readInterval(saved.scan_interval))}. ${sayNext(saved.next_at)}`,
    });
  };
  const other = <DurationField label="Interval" required help="5 minutes to 30 days." units={["m", "h", "d"]} min={LEAST} max={MOST} example="90" value={own} onChange={setOwn} />;
  return (
    <SmallForm title="Scan schedule" dirty={seconds !== now} label="Save" doing="Saving…" failed="The schedule could not be saved" say={sayStillHere} onSend={send} onClose={onClose}>
      <RadioField label="Scan all connections" required value={choice} onChange={setChoice} options={[...USUAL, { value: OTHER, label: "Custom interval" }]} under={{ [OTHER]: other }} />
    </SmallForm>
  );
}
