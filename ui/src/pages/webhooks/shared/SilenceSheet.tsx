import { useState } from "react";

import { setSilence, useSetSilence, useSourcesChanged, type ListedSource } from "@/api/admin/hooks/webhookList";
import { toastWithUndo } from "@/api/changes";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { DurationField } from "@/components/ui/quantity-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { sayMinutes, since } from "../words";

const DAY = 1440;
type Who = "usual" | "own" | "nobody";

const whoOf = ({ silent_own: own, silent_after_minutes: after }: ListedSource): Who => {
  if (!own) return "usual";
  return after ? "own" : "nobody";
};

/** Says when the message goes out that the new time asks for. */
function Soon({ source, minutes }: { source: ListedSource; minutes: number | null }) {
  const last = source.last_event_at;
  if (!last) return <p className="text-xs text-muted-foreground">No events received yet. The time starts with the first event.</p>;
  const late = minutes !== null && source.enabled && Date.now() - Date.parse(last) > minutes * 60_000;
  return late ? <p className="text-xs text-muted-foreground">The last event was {since(last)} ago, so an alert is sent as soon as you save.</p> : null;
}

function sayDone({ name, last_event_at: last }: ListedSource, { silent_after_minutes: after }: ListedSource): string {
  if (!after) return `Inactivity alerts for ${name} are turned off`;
  return `An alert is sent when ${name} receives no events for ${sayMinutes(after)}${last ? "" : ", starting with its first event"}`;
}

const minutesOf = (who: Who, minutes: number | null) => ({ usual: null, nobody: 0, own: minutes })[who];

/** After how long without an event people are told, for one source. */
export function SilenceSheet({ source, onClose }: { source: ListedSource; onClose: () => void }) {
  const [was] = useState({ who: whoOf(source), minutes: source.silent_after_minutes || DAY });
  const [who, setWho] = useState<Who>(was.who);
  const [minutes, setMinutes] = useState<number | null>(was.minutes);
  const save = useSetSilence();
  const changed = useSourcesChanged();
  const dirty = who !== was.who || (who === "own" && minutes !== was.minutes);
  const { name } = source;
  const submit = () => save.mutate({ name, minutes: minutesOf(who, minutes) }, {
    onSuccess: (row) => {
      onClose();
      toastWithUndo(sayDone(source, row), () => setSilence(name, row.before.minutes), () => void changed(), "The setting was restored");
    },
  });
  return (
    <Sheet
      open
      kind="small"
      title="Inactivity alert"
      about={name}
      dirty={dirty}
      busy={save.isPending}
      onClose={onClose}
      onSubmit={dirty ? submit : onClose}
      failure={save.error && <Note tone="error" title="The change could not be saved.">{save.error.message}</Note>}
      footer={<><Button type="button" variant="outline" disabled={save.isPending} onClick={onClose}>Cancel</Button><Button type="submit" busy={save.isPending && "Saving…"}>Save</Button></>}
    >
      <RadioField<Who>
        label="When no events are received"
        required
        value={who}
        onChange={setWho}
        options={[
          { value: "usual", label: "Use the default", help: "The time set under Webhooks in Settings." },
          { value: "own", label: "Use a different time", help: "The recipients are set under Webhooks in Settings." },
          { value: "nobody", label: "Off" },
        ]}
        under={{ own: <><DurationField label="Send an alert after" required units={["m", "h", "d"]} min={300} max={90 * 86_400} example="1 day" help="5 minutes to 90 days. Choose a time that is longer than the usual interval between events." value={minutes === null ? null : minutes * 60} onChange={(s) => setMinutes(s === null ? null : Math.round(s / 60))} /><Soon source={source} minutes={minutes} /></> }}
      />
    </Sheet>
  );
}
