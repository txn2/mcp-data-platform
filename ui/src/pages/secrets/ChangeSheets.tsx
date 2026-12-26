import * as React from "react";

import { readSecret, useChangeSecret, type SecretChange, type SecretDetails } from "@/api/admin/hooks/secrets";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { Button } from "@/components/ui/button";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { firstOf } from "@/lib/peopleWords";
import { LimitFields, limitOf, personasOf } from "./LimitFields";
import { DESTINATIONS, knownDestinations } from "./sources";
import { afterwards, sentTo, USES } from "./words";

interface ChangeProps {
  s: SecretDetails;
  onClose: () => void;
}

/** A window that changes one part of a secret, and asks when somebody else changed that part first. */
function Changing<D>({ s, onClose, title, small, said, part, children }: ChangeProps & {
  title: string;
  small?: boolean;
  said: (now: SecretDetails) => string;
  part: { label: string; read: (s: SecretDetails) => D; say: (value: D) => string; change: (draft: D, s: SecretDetails) => SecretChange };
  children: (draft: D, onDraft: (draft: D) => void, based: SecretDetails) => React.ReactNode;
}) {
  const [d, setD] = React.useState(() => part.read(s));
  const save = useChangeSecret(s.name, said);
  const first = useSavedFirst<SecretDetails & { version: string }>({
    start: { ...s, version: s.version ?? "" },
    read: async () => { const now = await readSecret(s.name); return { ...now, version: now.version ?? "" }; },
    differ: (was, now) => (part.say(part.read(was)) === part.say(part.read(now)) ? [] : [{ label: part.label, theirs: part.say(part.read(now)) || "None" }]),
    onTheirs: (theirs) => setD(part.read(theirs)),
  });
  const { based } = first;
  const dirty = JSON.stringify(part.change(d, based)) !== JSON.stringify(part.change(part.read(based), based));
  const submit = () => {
    if (!dirty) return onClose();
    return save.mutate({ version: based.version, change: part.change(d, based) }, { onSuccess: onClose, onError: (e) => void first.caught(e).then((clash) => clash && save.reset()) });
  };
  return (
    <Sheet
      open
      kind={small ? "small" : "form"}
      title={title}
      about={s.name}
      onClose={onClose}
      dirty={dirty}
      busy={save.isPending}
      onSubmit={submit}
      failure={first.note ?? (save.error && `Nothing was changed: ${save.error.message}`)}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" reason={first.note ? "Choose which values to keep first." : undefined} busy={save.isPending && "Saving…"}>Save</Button></>}
    >
      {children(d, setD, based)}
    </Sheet>
  );
}

const description = { label: "Description", read: (s: SecretDetails) => s.description, say: (v: string) => v, change: (v: string) => ({ description: v.trim() }) };

export function ChangeDescription(props: ChangeProps) {
  return (
    <Changing {...props} small title="Edit description" said={() => "Description saved"} part={description}>
      {(d, onDraft) => <TextAreaField label="Description" max={1000} help="What the secret is for and where the value comes from, so that someone else can replace it." value={d} onChange={onDraft} />}
    </Changing>
  );
}

const connections = {
  label: "Allowed destinations",
  read: (s: SecretDetails) => s.allow_connections,
  say: (v: string[]) => v.map(sentTo).join(", "),
  change: (v: string[]) => ({ allow_connections: v }),
};

export function ChangeDestinations(props: ChangeProps) {
  return (
    <Changing {...props} title="Allowed destinations" said={(now) => afterwards(now, "Allowed destinations saved")} part={connections}>
      {(d, onDraft, based) => (
        <>
          <PickManyField label="Connections and portal features" required missing="Choose at least one. To stop all use, delete the secret." source={DESTINATIONS} known={knownDestinations(based.allow_connections)} help="Requests to any other destination are rejected." value={d} onChange={onDraft} />
          <WhatChanges s={based} to={d} />
        </>
      )}
    </Changing>
  );
}

/** Who loses it, and what goes with it, before it is saved. */
function WhatChanges({ s, to }: { s: SecretDetails; to: string[] }) {
  const gone = s.sent_to.filter((x) => !to.includes(x.name));
  const signIn = s.uses.filter((u) => u.kind === "connection" && gone.some((x) => x.name === u.name)).map((u) => u.name);
  const through = gone.filter((x) => x.status === "automations_send").map((x) => x.label);
  const own = gone.filter((x) => USES[x.name] && x.status === "in_use");
  const bots = to.includes("bot_check");
  return (
    <>
      {own.map((x) => <Note key={x.name} tone="warn" title={`${x.label} use this secret now.`}>{x.name === "bot_check" ? "If you remove this destination, visitors can no longer be checked." : "If you remove this destination, tokens can no longer be signed."}</Note>)}
      {signIn.length > 0 && <Note tone="warn" title={`${firstOf(signIn)} ${signIn.length === 1 ? "uses" : "use"} this secret now.`}>If you remove this destination, their calls are rejected.</Note>}
      {through.length > 0 && <Note tone="warn" title={`Automations send it to ${firstOf(through)}.`}>If you remove this destination, their requests are rejected.</Note>}
      {bots && s.allow_personas.length > 0 && <Note tone="warn" title="The limit to selected personas is removed.">Bot checks run for every visitor, so they cannot be limited to personas.</Note>}
    </>
  );
}

const limit = {
  label: "Access",
  read: (s: SecretDetails) => limitOf(s.allow_personas),
  say: (v: ReturnType<typeof limitOf>) => (v.who === "all" ? "Everyone who can use one of the connections" : v.personas.join(", ")),
  change: (v: ReturnType<typeof limitOf>, s: SecretDetails) => ({ allow_personas: personasOf(v, s.allow_connections) }),
};

export function ChangeWho(props: ChangeProps) {
  return (
    <Changing {...props} title="Access" said={(now) => afterwards(now, "Access saved")} part={limit}>
      {(d, onDraft, based) => <LimitFields value={d} onChange={onDraft} connections={based.allow_connections} s={based} />}
    </Changing>
  );
}
