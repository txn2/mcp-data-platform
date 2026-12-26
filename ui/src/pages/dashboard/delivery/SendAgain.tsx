import * as React from "react";

import { useSendAgain, type Delivery, type DeliveryReason } from "@/api/admin/hooks/deliveries";
import { sayBulk } from "@/api/changes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { formatCount } from "@/lib/chart";
import { whyNot } from "@/lib/discussion";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";

const WEEK = 7 * 24 * 60 * 60_000;

/** What is to be sent again: chosen messages, or all with one reason. */
export type Again = { items: Delivery[] } | { reason: DeliveryReason };

const distinct = (all: (string | undefined)[]) => new Set(all.filter(Boolean)).size;

function sayWhere(items: Delivery[], nameOf: (email: string) => string): string {
  const only = items[0]!;
  if (items.length === 1) return `It goes to ${only.to ? nameOf(only.to) : only.channel}.`;
  const people = distinct(items.map((d) => d.to));
  const channels = distinct(items.map((d) => (d.to ? undefined : d.channel)));
  return `They go to ${[people && plural(people, "person", "people"), channels && plural(channels, "channel")].filter(Boolean).join(" and ")}, one after another.`;
}

function Chosen({ items, nameOf }: { items: Delivery[]; nameOf: (email: string) => string }) {
  const ready = items.filter((d) => d.can_resend);
  const refused = items.filter((d) => d.status === "failed" && !d.can_resend);
  const rest = items.length - ready.length - refused.length;
  const old = ready.filter((d) => Date.now() - Date.parse(d.created_at) > WEEK).length;
  return (
    <>
      <p>{sayWhere(ready, nameOf)}</p>
      {old > 0 && <p>{old === 1 && ready.length === 1 ? "It is" : plural(old, "of them is", "of them are")} older than 7 days. The text may be out of date.</p>}
      {rest > 0 && <p>{plural(rest, "message", "messages")} did not fail and {rest === 1 ? "is" : "are"} left alone.</p>}
      {refused.length > 0 && <p>{formatCount(refused.length)} cannot be sent again: {[...new Set(refused.map((d) => d.why_not))].join(" ")}</p>}
    </>
  );
}

const titleOf = (n: number) => `Send ${plural(n, "message")} again?`;

/** Asks before messages go out again, and says to whom. */
export function SendAgain({ again, nameOf, onClose, onSent, onFailed }: {
  again: Again;
  nameOf: (email: string) => string;
  onClose: () => void;
  /** They are on their way. The batch is the address of what comes of them. */
  onSent: (batch: string) => void;
  /** None can be sent again: shows the ones that failed. */
  onFailed: () => void;
}) {
  const send = useSendAgain();
  const [failed, setFailed] = React.useState("");
  const count = "reason" in again ? again.reason.count : again.items.filter((d) => d.can_resend).length;
  const close = (open: boolean) => { if (!open) onClose(); };
  if (count === 0) {
    return (
      <ConfirmDialog
        open onOpenChange={close} title="None of these can be sent again" confirmLabel="Show the failed ones" cancelLabel="Close" onConfirm={onFailed}
        description="Only a message that failed can be sent again, and only while its channel still exists and is on."
      />
    );
  }
  const run = async () => {
    setFailed("");
    try {
      const done = await send.mutateAsync("reason" in again ? { reason: again.reason.value } : { ids: again.items.map((d) => d.id) });
      onClose();
      if (done.batch) onSent(done.batch);
      if (done.skipped.length > 0) toast({ text: sayBulk(done, ["message is", "messages are"], "being sent again") });
    } catch (e) {
      setFailed(`Nothing was sent again: ${whyNot(e)}`);
    }
  };
  return (
    <ConfirmDialog
      open onOpenChange={close} title={titleOf(count)} confirmLabel={count === 1 ? "Send it again" : `Send ${formatCount(count)}`} cancelLabel="Do not send" destructive={false} error={failed} onConfirm={run}
      description={
        <div className="grid gap-2">
          {"reason" in again ? <><p>These are all messages of the history with this reason: {again.reason.name}. They go out one after another.</p><p>If the cause is not repaired, they fail again.</p></> : <Chosen items={again.items} nameOf={nameOf} />}
          <p className="text-muted-foreground">People with an account already have these messages in their Inbox.</p>
        </div>
      }
    />
  );
}
