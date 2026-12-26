import { useState } from "react";

import { useEditEnvironment } from "@/api/applications/environments";
import { readApplication } from "@/api/applications/one";
import type { Environment } from "@/api/applications/types";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { RadioField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { plural } from "@/lib/values";
import type { AppPage } from "../page/asks";
import { Buttons, refusal } from "../work/buttons";
import { WhoField } from "./rules";

type Versioned = Environment & { version: string };
const withVersion = (e: Environment): Versioned => ({ ...e, version: e.version ?? "" });
const sayWho = (e: Environment) => (e.who_may_release === "people" ? "People only" : "People and assistants");

/** Automations that may run there now and would stop, because its release does not have them. */
function Stops({ detail, environment }: Pick<AppPage, "detail"> & { environment: string }) {
  const names = (detail.script_parts ?? []).filter((s) => !s.pinned[environment]).map((s) => s.name);
  if (names.length === 0) return null;
  return <Note tone="warn" title={`${plural(names.length, "automation")} ${names.length === 1 ? "stops" : "stop"} in ${environment} until a release with ${names.length === 1 ? "it" : "them"} is there:`}>{names.join(", ")}</Note>;
}

/** Who releases into an environment, and what runs in it (#3370). */
export function EnvironmentSettingsSheet({ detail, id, environment, onClose }: AppPage & { environment: string; onClose: () => void }) {
  const of = (list: Environment[]) => withVersion(list.find((e) => e.name === environment)!);
  const start = of(detail.application.environments);
  const [who, setWho] = useState(start.who_may_release);
  const [only, setOnly] = useState(start.released_only);
  const first = useSavedFirst({
    start,
    read: () => readApplication(id).then((a) => of(a.environments)),
    differ: (was, theirs) => [
      ...(was.who_may_release === theirs.who_may_release ? [] : [{ label: "Who can release here", theirs: sayWho(theirs) }]),
      ...(was.released_only === theirs.released_only ? [] : [{ label: "Automations that are in no release yet", theirs: theirs.released_only ? "They do not run" : "They run" }]),
    ],
    onTheirs: (theirs) => { setWho(theirs.who_may_release); setOnly(theirs.released_only); },
  });
  const edit = useEditEnvironment(id, first.based);
  const dirty = who !== first.based.who_may_release || only !== first.based.released_only;
  const save = () => {
    if (!dirty) return onClose();
    return edit.mutate({ rules: { who_may_release: who, released_only: only } }, { onSuccess: onClose, onError: (e) => void first.caught(e).then((clash) => clash && edit.reset()) });
  };
  return (
    <Sheet
      open
      title={`Settings of ${environment}`}
      onClose={onClose}
      dirty={dirty}
      busy={edit.isPending}
      onSubmit={save}
      failure={first.note ?? refusal("The settings were not saved.", edit.error)}
      footer={<Buttons onClose={onClose} act="Save" busy={edit.isPending} reason={first.note ? "Choose first which values to keep." : undefined} />}
    >
      <WhoField value={who} onChange={setWho} />
      <RadioField
        label="Automations that are in no release yet"
        value={only ? "no" : "yes"}
        onChange={(v) => setOnly(v === "no")}
        options={[
          { value: "yes", label: "Run them", help: "Their newest saved version runs at once." },
          { value: "no", label: "Do not run them", help: "They run after the next release." },
        ]}
      />
      {only && !first.based.released_only && <Stops detail={detail} environment={environment} />}
    </Sheet>
  );
}
