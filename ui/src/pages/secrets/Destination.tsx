import type { SecretDestination } from "@/api/admin/hooks/secrets";
import { Status } from "@/components/ui/status";
import type { Tone } from "@/lib/status";
import { InnerLink } from "@/pages/connections/InnerLink";
import { pathOf, USES } from "./words";

const STATUS: Record<NonNullable<SecretDestination["status"]>, { word: string; tone: Tone }> = {
  signs_in: { word: "Used to sign in", tone: "ok" },
  waits: { word: "Waiting for a value", tone: "bad" },
  refused: { word: "The service rejected this value", tone: "bad" },
  cannot_use: { word: "Cannot use it", tone: "bad" },
  automations_send: { word: "Sent by automations", tone: "ok" },
  in_use: { word: "In use", tone: "ok" },
};

const about = (to: SecretDestination) => {
  if (to.use) return USES[to.name]?.about;
  return to.exists ? to.address : "No connection with this name yet";
};

/** One place a secret may be sent to: its address, and what happens there. */
export function Destination({ to, go }: { to: SecretDestination; /** Left out where nothing can be opened. */ go?: (path: string) => void }) {
  return (
    <li className="border-b py-1.5 last:border-b-0">
      {go && to.href ? <InnerLink to={pathOf(to.href)} go={go} className="font-medium">{to.label}</InnerLink> : <span className="font-medium wrap-anywhere">{to.label}</span>}
      <span className="block wrap-anywhere text-muted-foreground">{about(to)}</span>
      {to.status ? <Status {...STATUS[to.status]} /> : to.exists && !to.use && <Status word="Not used" tone="off" />}
    </li>
  );
}
