import { useState } from "react";

import { createEndpoint, type Access } from "@/api/automations/endpoints";
import { useHandlerWork } from "@/api/automations/schedules";
import { Button } from "@/components/ui/button";
import { ChecksField, RadioField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { whyNot } from "../words";
import { METHODS, slugOf } from "./endpointWords";
import { AddressField, AnsweringField, BotCheckField, CallersField } from "./fields";

const WAYS: { value: Access; label: string; help: string }[] = [
  { value: "authenticated", label: "Personas and API keys that you choose", help: "A person must be signed in. A system sends an API key." },
  { value: "bot_check", label: "Anyone, after a bot check", help: "For forms and websites. The check keeps out most automatic programs." },
  { value: "public", label: "Anyone, without a check", help: "Everyone who knows the address, also automatic programs." },
];

export const OpenToAll = () => <Note tone="warn" title="Everyone on the internet can call this automation">It works with the rights of its author, so check what it returns and what it changes.</Note>;

const START = { automation: null as PickItem | null, name: "", access: "authenticated" as Access, callers: [] as string[], check: "", methods: ["GET"] };
type Draft = typeof START;

const settingsOf = ({ name, access, callers, check, methods }: Draft) => ({
  endpoint: slugOf(name),
  methods,
  auth_mode: access,
  ...(access === "authenticated" && { callers }),
  ...(access === "bot_check" && { bot_check: check }),
});

const isAddress = (error: Error) => /name|address/i.test(error.message);

function WhoFields({ draft: { access, automation, callers, check }, set }: { draft: Draft; set: (change: Partial<Draft>) => void }) {
  return (
    <>
      <RadioField label="Who can call it" required value={access} onChange={(next) => set({ access: next })} options={WAYS} />
      {access === "public" && <OpenToAll />}
      {access === "authenticated" && automation && <CallersField all automation={automation.id} value={callers} onChange={(next) => set({ callers: next })} help="Administrators can always call it. If you choose nobody, only they can." />}
      {access === "bot_check" && <BotCheckField value={check} onChange={(next) => set({ check: next })} />}
    </>
  );
}

/** An address where an automation answers (#3403). */
export function NewEndpoint({ onClose, onMade }: { onClose: () => void; onMade: () => void }) {
  const [draft, setDraft] = useState(START);
  const set = (change: Partial<Draft>) => setDraft((d) => ({ ...d, ...change }));
  const work = useHandlerWork<unknown>();
  const refused = work.error && isAddress(work.error) ? whyNot(work.error) : undefined;
  const send = () => work.mutate(() => createEndpoint(draft.automation!.id, settingsOf(draft)), {
    onSuccess: () => {
      toast({ text: `/endpoints/${slugOf(draft.name)} answers requests now` });
      onMade();
      onClose();
    },
  });
  return (
    <Sheet
      open
      onClose={onClose}
      title="New endpoint"
      about="It starts with the usual limits. You change them on its page."
      dirty={draft !== START}
      busy={work.isPending}
      onSubmit={send}
      failure={work.error && !refused && <Note tone="error" title="The endpoint was not created">{whyNot(work.error)}</Note>}
      footer={<><Button type="button" variant="outline" disabled={work.isPending} onClick={onClose}>Cancel</Button><Button type="submit" busy={work.isPending && "Creating…"}>Create endpoint</Button></>}
    >
      <AnsweringField value={draft.automation} onChange={(automation) => set({ automation })} />
      <AddressField value={draft.name} onChange={(name) => { work.reset(); set({ name }); }} automation={draft.automation?.id ?? ""} suggested={draft.automation ? slugOf(draft.automation.name) : undefined} error={refused} />
      <WhoFields draft={draft} set={set} />
      <ChecksField label="What callers can send" required value={draft.methods} onChange={(methods) => set({ methods })} options={METHODS} />
    </Sheet>
  );
}
