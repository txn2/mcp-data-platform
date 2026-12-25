import { useMemo } from "react";
import { Globe } from "lucide-react";

import type { FieldProps } from "@/components/ui/field";
import { PickOneField } from "@/components/ui/picker";
import { homeZone, zoneName } from "@/lib/fieldTime";
import type { PickItem, PickSource } from "@/lib/picker";
import { timeOf } from "@/lib/scheduleWords";

// The language level of the build does not know it; every browser that the portal supports has it.
const known = () => (Intl as typeof Intl & { supportedValuesOf: (key: string) => string[] }).supportedValuesOf("timeZone");
const zones = () => ["UTC", ...known().filter((z) => z !== "UTC")];

const itemOf = (zone: string, now: number): PickItem => ({ id: zone, name: zoneName(zone), words: zone, detail: `${zone.includes("/") ? `${zone.split("/")[0]!.replace(/_/g, " ")}, ` : ""}now ${timeOf(now, zone)}`, group: zone === homeZone() ? "Yours" : undefined, icon: Globe });

/** The clock that a schedule goes by. */
export function ZoneField({ value, onChange, ...field }: Partial<FieldProps> & { value: string; onChange: (zone: string) => void }) {
  const source = useMemo((): PickSource => {
    const now = Date.now();
    const home = homeZone();
    return { word: ["time zone", "time zones"], placeholder: "Search cities", items: [itemOf(home, now), ...zones().filter((z) => z !== home).map((z) => itemOf(z, now))] };
  }, []);
  const help = value === homeZone() ? "This is your own." : `Yours is ${zoneName(homeZone())}.`;
  return <PickOneField label="Time zone" required missing="Choose a time zone." help={help} source={source} known={value ? [itemOf(value, Date.now())] : []} value={value || null} onChange={(id) => onChange(id ?? "")} {...field} />;
}
