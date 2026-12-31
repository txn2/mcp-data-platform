import { useMemo, useState } from "react";
import { Clock, UserRoundCheck } from "lucide-react";

import { useDeciders, useHolder, type Held, type HolderChange } from "@/api/portal/hooks/holder";
import type { WaitsOn } from "@/api/portal/hooks/waiting";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import type { PickSource } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { plural, sayWhen } from "@/lib/values";
import { firstName, isByHand, isHeldBy } from "@/lib/waiting";
import { useAuthStore } from "@/stores/auth";

interface Props {
  of: Held;
  on: WaitsOn;
  nameOf: (email: string) => string;
}

const useMe = () => (useAuthStore((s) => s.user?.email) ?? "").toLowerCase();

/** Whether HeldBy has something to say, which names who it waits on. */
export const saysHeldBy = (on: WaitsOn) => isByHand(on) || Boolean(on.days);

/** "Taken by Marcus Johnson 2 hours ago", or that somebody has had it for days (#3710). */
export function HeldBy({ on, nameOf }: Omit<Props, "of">) {
  const me = useMe();
  const [person = ""] = on.people;
  if (on.days) return <p className="flex items-start gap-1.5 font-medium text-warn"><Clock aria-hidden className="mt-0.5 size-4 shrink-0" />Waiting on {nameOf(person)} for {plural(on.days, "day")}</p>;
  if (!isByHand(on)) return null;
  const mine = isHeldBy(on, me);
  const when = on.at ? ` ${sayWhen(new Date(on.at))}` : "";
  const text = on.why === "taken" ? `Taken by ${mine ? "you" : nameOf(person)}${when}` : `${on.by ? nameOf(on.by) : "Someone"} handed this to ${mine ? "you" : nameOf(person)}${when}`;
  return <p className="flex items-start gap-1.5"><UserRoundCheck aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />{text}</p>;
}

type Send = (what: HolderChange, text: string) => void;

/** "Remind Priya", or when that was last done. */
function Remind({ on, name, main, busy, send }: { on: WaitsOn; name: string; main?: boolean; busy: boolean; send: Send }) {
  return (
    <Button type="button" variant={main ? "default" : "outline"} disabled={busy || Boolean(on.reminded_at)} onClick={() => send({ does: "remind" }, `${name} was reminded`)}>
      {on.reminded_at ? `Reminded ${sayWhen(new Date(on.reminded_at))}` : `Remind ${firstName(name)}`}
    </Button>
  );
}

/** What makes a request somebody's: taking it, handing it over, putting it back, and a reminder. */
export function HolderButtons({ of, on, nameOf, main }: Props & { /** The reminder is the first button of the page. */ main?: boolean }) {
  const me = useMe();
  const [handing, setHanding] = useState(false);
  const change = useHolder(of, on);
  const mine = isHeldBy(on, me);
  const busy = change.isPending;
  const send: Send = (what, text) => change.mutate(what, { onSuccess: () => toast({ text }), onError: (e) => toast({ text: `This could not be saved. ${e.message}` }) });
  const reminds = !mine && on.people.length > 0 && (main || Boolean(on.days));
  return (
    <>
      {reminds && <Remind on={on} name={nameOf(on.people[0]!)} main={main} busy={busy} send={send} />}
      {!mine && <Button type="button" variant="outline" disabled={busy} onClick={() => send({ does: "take" }, "This request is yours now")}>Take it</Button>}
      <Button type="button" variant="outline" disabled={busy} onClick={() => setHanding(true)}>Hand to…</Button>
      {mine && isByHand(on) && <Button type="button" variant="link" disabled={busy} onClick={() => send({ does: "put_back" }, "Put back for the others")}>Put back</Button>}
      {handing && <HandSheet of={of} on={on} onClose={() => setHanding(false)} />}
    </>
  );
}

const NOTE_MAX = 500;

function HandSheet({ of, on, onClose }: Pick<Props, "of" | "on"> & { onClose: () => void }) {
  const me = useMe();
  const { data, isError, refetch } = useDeciders(of);
  const [person, setPerson] = useState<string | null>(null);
  const [note, setNote] = useState("");
  const change = useHolder(of, on);
  const source = useMemo<PickSource>(() => ({
    word: ["person", "people"], placeholder: "Search people who can decide",
    items: (data ?? []).filter((p) => p.email.toLowerCase() !== me).map((p) => ({ id: p.email, name: p.name || p.email, email: p.email, detail: p.name ? p.email : undefined })),
    loading: !data && !isError, failed: isError, onRetry: () => void refetch(),
  }), [data, isError, refetch, me]);
  const name = data?.find((p) => p.email === person)?.name ?? person ?? "";
  const hand = () => {
    if (!person) return;
    change.mutate({ does: "hand", person, note: note.trim() || undefined }, {
      onSuccess: (now) => {
        toast({ text: now?.notified ? `Handed to ${name}, who was notified` : `Handed to ${name}. No notification could be sent` });
        onClose();
      },
    });
  };
  return (
    <Sheet
      open onClose={onClose} title="Hand to another person" dirty={person !== null || note !== ""} busy={change.isPending} onSubmit={hand} failure={change.isError ? change.error.message : undefined}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={change.isPending && "Saving…"}>Hand over</Button></>}
    >
      <PickOneField label="Person" required missing="Select a person." help="People who can decide this request." source={source} value={person} onChange={setPerson} />
      <TextAreaField label="Message" value={note} max={NOTE_MAX} rows={3} onChange={setNote} />
      <p>They are notified, and the request waits on them. You can still decide it.</p>
    </Sheet>
  );
}
