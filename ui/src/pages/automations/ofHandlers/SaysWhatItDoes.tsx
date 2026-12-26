import type { CallHandlerKind } from "@/api/admin/hooks/connectionHandlers";
import type { OfHandler } from "@/api/automations/of";
import { HANDLER_KINDS, sayConditions, sayWho, someOf } from "@/pages/connections/handlers/words";

/** A policy, a transform or a watch in one sentence. */
export function SaysWhatItDoes({ handler: h, nameOf }: { handler: OfHandler; nameOf: (email: string) => string }) {
  const { does, when } = HANDLER_KINDS[h.type as CallHandlerKind];
  const who = sayWho({ personas: h.personas, users: h.users }, nameOf);
  if (!h.enabled) return null;
  return (
    <p className="wrap-anywhere">
      {does} <b className="font-semibold">{h.operations?.length ? someOf(h.operations, 3) : "every call"}</b> on “{h.connection}”{sayConditions(h.conditions ?? [])}, for {who === "Everyone" ? "everyone" : who}, {when}.
    </p>
  );
}
