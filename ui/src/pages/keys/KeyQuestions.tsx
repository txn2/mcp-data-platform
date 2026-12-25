import { useDeleteKeys, useReplaceKey, type ApiKey } from "@/api/admin/hooks/apiKeys";
import { sayBulk } from "@/api/changes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { firstOf } from "@/lib/peopleWords";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { plural, sayWhen } from "@/lib/values";
import { isBroken, neverUsed } from "./words";

const WEEK = 7 * 86_400_000;
const usedLately = (k: ApiKey) => !isBroken(k) && Boolean(k.last_used_at) && Date.now() - new Date(k.last_used_at!).getTime() < WEEK;

/** "It was last used 2 hours ago, with 312 calls in 7 days." */
function lastUse(k: ApiKey): string {
  if (!k.last_used_at) return neverUsed(k) ? "It was never used." : "It is not known when it was last used.";
  return `It was last used ${sayWhen(new Date(k.last_used_at))}${k.calls ? `, with ${plural(k.calls, "call")} in 7 days` : ""}.`;
}

/** Gives a key a new value. The old one stops at once. */
export function ReplaceKey({ k, onClose, onMade }: { k: ApiKey; onClose: () => void; onMade: (made: { key: ApiKey; value: string }) => void }) {
  const replace = useReplaceKey();
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Replace the key ${nameInTitle(k.label, "key")}?`}
      name={k.label}
      description={<><p>You get a new key with the same name and the same access. The one in use stops working at once, so the program needs the new one right away.</p><p className="mt-2">{lastUse(k)}</p></>}
      confirmLabel="Replace the key"
      busyLabel="Replacing…"
      cancelLabel="Keep the old one"
      destructive
      onConfirm={() => replace.mutateAsync(k.name).then(onMade, (e: Error) => { throw new Error(`The key was not replaced: ${e.message}. The old one still works.`); })}
    />
  );
}

function WhatStops({ keys }: { keys: ApiKey[] }) {
  const [k] = keys as [ApiKey];
  if (keys.length > 1) {
    const used = keys.filter(usedLately);
    if (used.length === 0) return <p>None of them was used in the last 7 days.</p>;
    return <p>{used.length === 1 ? "One of them was" : `${used.length} of them were`} used in the last 7 days: {firstOf(used.map((u) => u.label))}. The programs that use them stop working at once.</p>;
  }
  if (k.state === "ended") return <p>It has ended, so nothing stops working.</p>;
  if (isBroken(k)) return <p>It can use nothing now.</p>;
  return <p>The program that uses it stops working at once. {lastUse(k)}{k.contact && ` Ask ${k.contact} if you are not sure.`}</p>;
}

/** Deletes one key, or several. Those of the configuration file stay. */
export function DeleteKeys({ keys: asked, onClose, onDone }: { keys: ApiKey[]; onClose: () => void; onDone: () => void }) {
  const remove = useDeleteKeys();
  const keys = asked.filter((k) => k.set_in !== "file");
  const stay = asked.length - keys.length;
  if (keys.length === 0) return <ConfirmDialog open onOpenChange={onClose} blocked title="These cannot be deleted here" description="They are set in the configuration file of the server." />;
  const one = keys.length === 1 ? keys[0]! : null;
  const run = async () => {
    const result = await remove.mutateAsync(keys.map((k) => k.name)).catch((e: Error) => { throw new Error(`Nothing was deleted: ${e.message}.`); });
    toast({ text: one ? `The key ${nameInTitle(one.label, "key")} is deleted` : sayBulk(result, ["key", "keys"], "deleted") });
    onDone();
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={one ? `Delete the key ${nameInTitle(one.label, "key")}?` : `Delete ${plural(keys.length, "key")}?`}
      name={one?.label}
      description={<><WhatStops keys={keys} /><p className="mt-2">This cannot be undone.</p>{stay > 0 && <p className="mt-2">{stay === 1 ? "One stays, because it is" : `${stay} stay, because they are`} set in the configuration file.</p>}</>}
      confirmLabel="Delete"
      cancelLabel={one ? "Keep it" : "Keep them"}
      destructive
      onConfirm={run}
    />
  );
}
