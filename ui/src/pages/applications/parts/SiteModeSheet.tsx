import { useState } from "react";

import { useSiteMode } from "@/api/applications/parts";
import { RadioField } from "@/components/ui/choice-field";
import { Sheet } from "@/components/ui/sheet";
import type { AppPage } from "../page/asks";
import { Buttons, refusal } from "../work/buttons";
import type { PartRow } from "./partRows";

/** Whether a site moves with each release of the application, or by itself. */
export function SiteModeSheet({ id, row, onClose }: AppPage & { row: PartRow; onClose: () => void }) {
  const was = row.site?.release_mode ?? "linked";
  const [mode, setMode] = useState(was);
  const set = useSiteMode(id);
  return (
    <Sheet
      open
      kind="small"
      title="When is this site updated?"
      about={row.name}
      onClose={onClose}
      dirty={mode !== was}
      busy={set.isPending}
      onSubmit={() => (mode === was ? onClose() : set.mutate({ id: row.part.id, mode }, { onSuccess: onClose }))}
      failure={refusal("The setting was not saved.", set.error)}
      footer={<Buttons onClose={onClose} act="Save" busy={set.isPending} again={set.isError} />}
    >
      <RadioField
        label="Updates"
        value={mode}
        onChange={setMode}
        options={[
          { value: "linked", label: "Separately", help: "The site changes only when somebody releases it, or selects it when releasing the application." },
          { value: "coupled", label: "With each release", help: `When a release reaches ${row.part.id.split("/")[1] ?? "its environment"}, the site moves to its next version at the same time.` },
        ]}
      />
    </Sheet>
  );
}
