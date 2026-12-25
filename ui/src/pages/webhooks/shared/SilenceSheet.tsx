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
  if (!last) return <p className="text-xs text-muted-foreground">It has not received an event yet. This counts from its first event on.</p>;
  const late = minutes !== null && source.enabled && Date.now() - Date.parse(last) > minutes * 60_000;
  return late ? <p className="text-xs text-muted-foreground">Its last event was {since(last)} ago, so they are told right after you save.</p> : null;
}

function sayDone({ name, last_event_at: last }: ListedSource, { silent_after_minutes: after }: ListedSource): string {
  if (!after) return `Nobody is told when ${name} is silent`;
  return `People are told when ${name} is silent for ${sayMinutes(after)}${last ? "" : ", from its first event on"}`;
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
      toastWithUndo(sayDone(source, row), () => setSilence(name, row.before.minutes), () => void changed(), "The time is as it was");
    },
  });
  return (
    <Sheet
      open
      kind="small"
      title="When it is silent"
      about={name}
      dirty={dirty}
      busy={save.isPending}
      onClose={onClose}
      onSubmit={dirty ? submit : onClose}
      failure={save.error && <Note tone="error" title="Nothing was changed.">{save.error.message}</Note>}
      footer={<><Button type="button" variant="outline" disabled={save.isPending} onClick={onClose}>Cancel</Button><Button type="submit" busy={save.isPending && "Saving…"}>Save</Button></>}
    >
      <RadioField<Who>
        label="When no event comes for a while"
        required
        value={who}
        onChange={setWho}
        options={[
          { value: "usual", label: "As for every source", help: "The time that is set in Settings, Webhooks." },
          { value: "own", label: "Tell people after a time of its own", help: "The people chosen in Settings, Webhooks, are told." },
          { value: "nobody", label: "Nobody is told" },
        ]}
        under={{ own: <><DurationField label="Tell them after" required units={["m", "h", "d"]} min={300} max={90 * 86_400} example="1 day" help="From 5 minutes to 90 days. Choose a time longer than the usual break between two events." value={minutes === null ? null : minutes * 60} onChange={(s) => setMinutes(s === null ? null : Math.round(s / 60))} /><Soon source={source} minutes={minutes} /></> }}
      />
    </Sheet>
  );
}
