import { BarChart3 } from "lucide-react";

import { Say } from "@/components/ui/say";

/** What a tab says without a metrics server. */
export const NoMetrics = ({ what }: { /** "Numbers about API requests" */ what: string }) => (
  <Say icon={BarChart3} title={`${what} are not collected`}>They come from a metrics server (Prometheus), and this platform has none. Someone who runs the platform can connect one.</Say>
);
