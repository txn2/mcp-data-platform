import { useState } from "react";

import { useEditApplication } from "@/api/applications/one";
import type { SitePart } from "@/api/applications/types";
import { RadioField } from "@/components/ui/choice-field";
import { NumberField } from "@/components/ui/quantity-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import type { AppPage } from "../page/asks";
import { fits } from "../interfaceVersion";
import { siteName } from "../words";
import { Buttons, refusal } from "../work/buttons";

const MOST = 9_999;

const nextOf = (answer: "same" | "up" | "own", now: number, own: number | null) => ({ same: now, up: now + 1, own: own ?? now })[answer];

/** Which sites a release would be refused for. */
function Broken({ sites, next }: { sites: SitePart[]; next: number }) {
  const one = sites.length === 1;
  if (sites.length === 0) return null;
  return (
    <Note tone="warn" title={one ? "This site will not work with the next release:" : "These sites will not work with the next release:"}>
      {sites.map((s) => siteName(s.part_id)).join("; ")}. The release is refused until {one ? "it has" : "each of them has"} a version that works with interface version {next}.
    </Note>
  );
}

/** The number that sites are checked against before a release (#3373). */
export function InterfaceSheet({ detail, onClose }: AppPage & { onClose: () => void }) {
  const { application, site_parts } = detail;
  const now = application.contract_version ?? 0;
  const [answer, setAnswer] = useState<"same" | "up" | "own">("same");
  const [own, setOwn] = useState<number | null>(now);
  const edit = useEditApplication(application);
  const next = nextOf(answer, now, own);
  const broken = next === now ? [] : (site_parts ?? []).filter((s) => !fits(s.contract, next));
  const save = () => (next === now ? onClose() : edit.mutate({ change: { contract_version: next }, said: `The interface version is now ${next}` }, { onSuccess: onClose }));
  return (
    <Sheet
      open
      kind="small"
      title="Interface version"
      about={`Version ${now} now`}
      onClose={onClose}
      dirty={next !== now}
      busy={edit.isPending}
      onSubmit={save}
      failure={refusal("The interface version was not saved.", edit.error)}
      footer={<Buttons onClose={onClose} act="Save" busy={edit.isPending} again={edit.isError} />}
    >
      <RadioField
        label="Do the changes since the last release break the sites?"
        value={answer}
        onChange={setAnswer}
        options={[
          { value: "same", label: "No, the sites work without changes", help: `The interface version stays ${now}.` },
          { value: "up", label: "Yes, the sites have to change too", help: `The interface version becomes ${now + 1}.` },
          { value: "own", label: "Set another number", help: "To correct a mistake, for example." },
        ]}
      />
      {answer === "own" && <NumberField label="Number" required min={0} max={MOST} value={own} onChange={setOwn} />}
      <Broken sites={broken} next={next} />
    </Sheet>
  );
}
