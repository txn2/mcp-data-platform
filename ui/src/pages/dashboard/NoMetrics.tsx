import { BarChart3 } from "lucide-react";

import { Say } from "@/components/ui/say";

/** What a tab says without a metrics server. */
export const NoMetrics = ({ what }: { /** "Data about API requests" */ what: string }) => (
  <Say icon={BarChart3} title={`${what} is not available`}>This data requires a metrics server (Prometheus). Ask the server administrator to connect one.</Say>
);
