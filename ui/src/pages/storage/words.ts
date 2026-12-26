import { formatBytes } from "@/lib/format";
import { plural } from "@/lib/values";
import type { Place } from "./stores";

export const SETTINGS = "/admin/settings/storage";

export const sayGrowth = (bytes: number): string => `${bytes < 0 ? "−" : "+"}${formatBytes(Math.abs(bytes))} per day`;

const DAY = 24;
/** "2 days", "9 hours" */
const sayHours = (hours: number) => (hours >= DAY ? plural(Math.round(hours / DAY), "day") : plural(Math.floor(hours), "hour"));

/** Why the growth of a place is not known yet. */
export const sayMeasured = (p?: Pick<Place, "measured" | "needed">): string =>
  p ? `Growth is calculated after ${sayHours(p.needed)} of measurements. So far: ${sayHours(p.measured)}.` : "";
