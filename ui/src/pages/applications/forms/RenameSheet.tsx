import { useState } from "react";

import { useRenameApplication, useRenamePreview, type RenamePreview } from "@/api/applications/one";
import type { Application } from "@/api/applications/types";
import { LoadingRows, Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { useDebounced } from "@/lib/useDebounced";
import { checkName, NAME_MOST } from "../make/draft";
import type { AppPage } from "../page/asks";
import { sentence } from "../words";
import { Buttons, refusal } from "../work/buttons";

/** What moves with the name, before it is changed. */
function Moves({ preview }: { preview: RenamePreview }) {
  const { address_now, address_after, changes, unchanged } = preview;
  const effects = (changes ?? []).length > 0 && <ul className="grid list-disc gap-1 pl-4.5">{changes!.map((c) => <li key={c} className="wrap-anywhere">{c}</li>)}</ul>;
  return (
    <>
      {address_now && (
        <Note tone="warn" title="This web address changes:">
          <p>{address_now}</p>
          <p>becomes {address_after}</p>
          <div className="mt-1.5">{effects}</div>
        </Note>
      )}
      <section aria-label="What the name changes" className="grid gap-1">
        {!address_now && effects}
        <p>Releases, data, variables and secrets are kept.</p>
        {(unchanged ?? []).length > 0 && <><p className="mt-1 font-semibold">What keeps the old name</p><ul className="grid list-disc gap-1 pl-4.5">{unchanged!.map((c) => <li key={c}>{c}</li>)}</ul></>}
      </section>
    </>
  );
}

/** Whether the name can be used, asked for once the typing stops. */
function useTyped(application: Application) {
  const [name, setName] = useState(application.name);
  const settled = useDebounced(name, 300);
  const changed = name !== application.name && checkName(name) === "";
  const { data } = useRenamePreview(application.id, settled, changed && settled === name);
  const preview = changed && settled === name ? data : undefined;
  const problem = preview?.problem ? sentence(preview.problem) : undefined;
  return { name, setName, changed, preview: problem ? undefined : preview, problem, waiting: changed && !preview, same: name === application.name };
}

/** Another name, and with it another web address (#3369). */
export function RenameSheet({ detail: { application }, onClose }: AppPage & { onClose: () => void }) {
  const { name, setName, changed, preview, problem, waiting, same } = useTyped(application);
  const rename = useRenameApplication(application);
  return (
    <Sheet
      open
      title="Rename the application"
      about={application.name}
      onClose={onClose}
      dirty={!same}
      busy={rename.isPending}
      onSubmit={() => changed && rename.mutate(name, { onSuccess: onClose })}
      failure={refusal("The application was not renamed.", rename.error)}
      footer={<Buttons onClose={onClose} act="Rename" busy={rename.isPending} doing="Renaming…" reason={same ? "This is the current name." : problem} />}
    >
      <TextField label="Name" required max={NAME_MOST} value={name} onChange={(next) => setName(next.toLowerCase().replace(/[\s_]/g, "-"))} check={checkName} error={problem} help="Small letters, numbers and dashes. The name is part of the web addresses of the application." />
      {waiting && <LoadingRows rows={2} />}
      {preview && <Moves preview={preview} />}
    </Sheet>
  );
}
