import type { WaitsOn } from "@/api/portal/hooks/waiting";

/** Whose a request became by hand, and what waited too long (#3710). */
export const holders = new Map<string, WaitsOn>();
