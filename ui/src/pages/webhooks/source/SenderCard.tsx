import type { SourcePage } from "@/api/admin/hooks/webhookList";
import type { WebhookAuthView, WebhookSourceDetail } from "@/api/admin/types";
import { Button } from "@/components/ui/button";
import { sayWhen } from "@/lib/values";
import { sourceAt } from "../words";
import { Known, Part } from "./parts";
import { proofFacts, sayLimits, sayTestOfAddress, senderName, type FactOf } from "./senderFacts";

function saySecret({ mode, secret_set: set, secret_set_at: at }: WebhookAuthView): string {
  if (!set) return "Not set";
  if (mode === "ed25519") return "Stored";
  return `${at ? `Entered ${sayWhen(new Date(at))}` : "Stored"}. Nobody can read it here`;
}

/** Everything the sender has to match, to compare with its page. */
export function SenderCard({ source, detail, go }: { source: SourcePage; detail: WebhookSourceDetail; go: (path: string) => void }) {
  const { auth, config } = detail.source;
  const facts: FactOf[] = [
    ["Sender", senderName(auth)],
    ...proofFacts(auth),
    [auth.mode === "ed25519" ? "Public key" : "Secret", saySecret(auth)],
    ["Test of the address", sayTestOfAddress(config)],
    ["Limits", sayLimits(config)],
  ];
  return (
    <Part title="For the sender">
      <Known facts={facts} />
      <div><Button type="button" variant="link" className="px-0" onClick={() => go(`${sourceAt(source.name, "edit")}?at=example`)}>Try an example request</Button></div>
    </Part>
  );
}
