import { formatBytes } from "@/lib/format";
import { plural } from "@/lib/values";
import type { Place } from "./stores";

export const SETTINGS = "/admin/settings/storage";

export const sayGrowth = (bytes: number): string => `${bytes < 0 ? "−" : "+"}${formatBytes(Math.abs(bytes))} a day`;

const DAY = 24;
/** "2 days", "9 hours" */
const sayHours = (hours: number) => (hours >= DAY ? plural(Math.round(hours / DAY), "day") : plural(Math.floor(hours), "hour"));

/** Why the growth of a place is not known yet. */
export const sayMeasured = (p?: Pick<Place, "measured" | "needed">): string =>
  p ? `How fast it grows is known after ${sayHours(p.needed)} of measuring. So far: ${sayHours(p.measured)}.` : "";
