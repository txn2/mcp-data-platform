import type { Lately } from "@/api/automations/endpoints";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { useIsMobile } from "@/hooks/useIsMobile";

/** The numbers of endpoints are of a day or a week. */
export function LatelySwitch({ at, onChange, className }: { at: Lately; onChange: (at: Lately) => void; className?: string }) {
  const phone = useIsMobile();
  const say = (text: string) => (phone ? text : `Last ${text}`);
  return <SegmentedControl className={className} label="Time of the numbers" value={at} onChange={onChange} options={[{ value: "24h", label: "Last 24 hours", text: say("24 hours") }, { value: "7d", label: "Last 7 days", text: say("7 days") }]} />;
}
