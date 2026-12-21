import { Badge } from "@/components/ui/badge";

/** WaitingBadge marks a stored secret that has no value yet, and a connection
 * that sends one (#3199). */
export function WaitingBadge() {
  return <Badge variant="warning">Waiting for a value</Badge>;
}
