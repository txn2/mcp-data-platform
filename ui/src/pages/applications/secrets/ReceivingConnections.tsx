import { useState } from "react";
import { Cable } from "lucide-react";

import { readSecretConnections, useSecretConnections, type SecretConnections } from "@/api/applications/secrets";
import { useProjectConnections } from "@/api/portal/hooks/linkCandidates";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";
import { Sheet } from "@/components/ui/sheet";
import type { AppPage } from "../page/asks";
import { Buttons, refusal } from "../work/buttons";

const itemOf = (name: string) => ({ id: name, name, icon: Cable });
const FEW = 5;
const MOST = 20;

/** What stops working when a connection is taken out. */
function Lost({ names }: { names: string[] }) {
  if (names.length === 0) return null;
  return <Note tone="warn" title={`After you save, requests to ${names.length === 1 ? names[0] : "these connections"} that use a secret of this application fail.`}>{names.length > 1 && names.join(", ")}</Note>;
}

const namesOf = ({ connections }: SecretConnections) => (connections ?? []).map((c) => c.name);
/** The ones that a save may keep. */
const thereOf = ({ connections }: SecretConnections) => (connections ?? []).filter((c) => c.available).map((c) => c.name);

function ConnectionsSheet({ id, detail, settings, used, onClose }: AppPage & { settings: SecretConnections; used: boolean; onClose: () => void }) {
  const [chosen, setChosen] = useState(thereOf(settings));
  const first = useSavedFirst({
    start: settings,
    read: () => readSecretConnections(id),
    differ: (was, theirs) => (namesOf(was).join("\n") === namesOf(theirs).join("\n") ? [] : [{ label: "Connections", theirs: namesOf(theirs).join(", ") || "None" }]),
    onTheirs: (theirs) => setChosen(thereOf(theirs)),
  });
  const there = thereOf(first.based);
  const { data, isError, refetch } = useProjectConnections();
  const save = useSecretConnections(id);
  const lost = there.filter((n) => !chosen.includes(n));
  const dirty = chosen.join("\n") !== there.join("\n");
  return (
    <Sheet
      open
      title="Connections that can receive the secrets"
      about={detail.application.name}
      onClose={onClose}
      dirty={dirty}
      busy={save.isPending}
      onSubmit={() => save.mutate({ connections: chosen, old: namesOf(first.based), version: first.based.version }, { onSuccess: onClose, onError: (e) => void first.caught(e).then((clash) => clash && save.reset()) })}
      failure={first.note ?? refusal("The connections were not saved.", save.error)}
      footer={<Buttons onClose={onClose} act="Save" busy={save.isPending} again={save.isError} reason={first.note ? "Select which values to keep first." : undefined} />}
    >
      <PickManyField
        label="Connections"
        value={chosen}
        onChange={setChosen}
        max={MOST}
        known={there.map(itemOf)}
        source={{ word: ["connection", "connections"], placeholder: "Search connections", items: (data ?? []).map(itemOf), loading: !data && !isError, failed: isError, onRetry: () => void refetch() }}
        help={`Up to ${MOST}. The secrets of this application are sent to no other connection.`}
      />
      {used && <Lost names={lost} />}
    </Sheet>
  );
}

/** The chosen connections, or the way to choose the first one. */
function Chosen({ connections, onChoose }: { connections: NonNullable<SecretConnections["connections"]>; onChoose: () => void }) {
  const [all, setAll] = useState(false);
  if (connections.length === 0) {
    return (
      <div className="mt-2 grid justify-items-start gap-2">
        <p><b>Select a connection first.</b> Until then, secrets cannot be entered in this application.</p>
        <Button type="button" onClick={onChoose}>Select connections…</Button>
      </div>
    );
  }
  return (
    <>
      <ul className="mt-1 divide-y">
        {(all ? connections : connections.slice(0, FEW)).map((c) => (
          <li key={c.name} className="flex items-start gap-2 py-2">
            <Cable aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
            <span className="min-w-0 flex-1 wrap-anywhere">{c.name}{!c.available && <span className="block text-xs text-muted-foreground">It was deleted, or you may not use it. If it was deleted, remove it from the list.</span>}</span>
            {!c.available && <Badge variant="outline" className="text-warn">Not available</Badge>}
          </li>
        ))}
      </ul>
      {connections.length > FEW && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${connections.length}`}</Button>}
    </>
  );
}

/** Where the secrets of the application may go. No other connection gets one. */
export function ReceivingConnections({ settings, used, ...page }: AppPage & { settings?: SecretConnections; used: boolean }) {
  const [editing, setEditing] = useState(false);
  const connections = settings?.connections ?? [];
  const edit = () => setEditing(true);
  return (
    <SectionCard title="Connections that can receive the secrets" action={connections.length > 0 && <Button type="button" variant="ghost" aria-label="Edit the connections" onClick={edit}>Edit…</Button>}>
      <p className="max-w-[80ch] text-muted-foreground">Each secret can be sent to any of these connections, and to no other. Secrets cannot be viewed in the portal.</p>
      {settings ? <Chosen connections={connections} onChoose={edit} /> : <div className="mt-1 flex h-9 items-center"><Skeleton className="h-3 w-40" /></div>}
      {editing && settings && <ConnectionsSheet {...page} settings={settings} used={used} onClose={() => setEditing(false)} />}
    </SectionCard>
  );
}
