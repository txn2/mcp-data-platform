import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useIsMobile } from "@/hooks/useIsMobile";

/** The parts of a list, side by side. On a phone, where they do not fit, a list to choose from. */
export function Segments<T extends string>({ label = "Show", now, onShow, options }: { label?: string; now: T; onShow: (v: T) => void; options: [value: T, text: string][] }) {
  const phone = useIsMobile();
  if (!phone) return <SegmentedControl label={label} value={now} onChange={onShow} options={options.map(([value, text]) => ({ value, text, label: text }))} />;
  return (
    <Select value={now} onValueChange={(v) => onShow(v as T)}>
      <SelectTrigger aria-label={label} className="min-w-0 flex-1"><SelectValue /></SelectTrigger>
      <SelectContent>{options.map(([value, text]) => <SelectItem key={value} value={value}>{text}</SelectItem>)}</SelectContent>
    </Select>
  );
}
