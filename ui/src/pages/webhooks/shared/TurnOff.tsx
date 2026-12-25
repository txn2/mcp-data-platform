import type { ReactNode } from "react";

import { setEnabled, useSetEnabled, useSourcesChanged, type ListedSource } from "@/api/admin/hooks/webhookList";
import { toastWithUndo } from "@/api/changes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { whileOff } from "../words";

const starts = ({ automations }: ListedSource): string => {
  if (automations.length === 0) return "";
  return automations.length === 1 ? `The automation “${automations[0]!.name}” no longer starts with its events.` : `${plural(automations.length, "automation")} no longer start with its events.`;
};

/** What stops when its events stop. */
export const Stops = ({ source }: { source: ListedSource }) => (starts(source) ? <p>{starts(source)}</p> : null);

/** Asks before a source is turned off, and says what is lost meanwhile. */
export function TurnOff({ source, more, onClose }: { source: ListedSource; more?: ReactNode; onClose: () => void }) {
  const set = useSetEnabled();
  const changed = useSourcesChanged();
  return (
    <ConfirmDialog
      open
      destructive
      onOpenChange={(open) => !open && onClose()}
      title={`Turn off ${nameInTitle(source.name, "source")}?`}
      confirmLabel="Turn off"
      cancelLabel="Keep it on"
      loading={set.isPending}
      error={set.error ? `It is still on: ${set.error.message}` : undefined}
      description={<><p>{whileOff(source)}</p><Stops source={source} />{more}<p>The events that it has are kept.</p></>}
      onConfirm={() => set.mutate({ name: source.name, enabled: false }, {
        onSuccess: () => {
          onClose();
          toastWithUndo(`${source.name} is turned off`, () => setEnabled(source.name, true), () => void changed(), `${source.name} is on again`);
        },
      })}
    />
  );
}

/** Turns a source on, which opens its mailbox or database first. */
export function useTurnOn(onRefused?: (why: string) => void) {
  const set = useSetEnabled();
  const changed = useSourcesChanged();
  return {
    busy: set.isPending,
    run: ({ name, kind }: Pick<ListedSource, "name" | "kind">) => set.mutate({ name, enabled: true }, {
      onSuccess: () => toastWithUndo(`${name} is turned on${kind === "http" ? ". It accepts requests from now on" : ""}`, () => setEnabled(name, false), () => void changed(), `${name} is off again`),
      onError: (e) => (onRefused ? onRefused(e.message) : toast({ text: `${name} is still off: ${e.message}` })),
    }),
  };
}
