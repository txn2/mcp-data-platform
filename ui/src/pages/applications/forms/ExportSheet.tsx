import { useExport } from "@/api/applications/bundle";
import { Sheet } from "@/components/ui/sheet";
import { toast } from "@/lib/toast";
import type { AppPage } from "../page/asks";
import { Buttons, refusal } from "../work/buttons";

/** One release as a file for another portal, and what stands in it (#3375). */
export function ExportSheet({ detail: { application }, release, onClose }: AppPage & { release: number; onClose: () => void }) {
  const get = useExport(application.id, application.name);
  const run = () => get.mutate(release, { onSuccess: (file) => { onClose(); toast({ text: `${file} was saved` }); } });
  return (
    <Sheet
      open
      kind="small"
      title={`Export release ${release}`}
      about={application.name}
      onClose={onClose}
      dirty={false}
      busy={get.isPending}
      onSubmit={run}
      failure={refusal("The release was not exported.", get.error)}
      footer={<Buttons onClose={onClose} act="Export" busy={get.isPending} doing="Exporting…" again={get.isError} />}
    >
      <p>The file contains the automations and migrations of this release. Import it in another portal to create the same application there.</p>
      <p>It does not contain variables, secrets or sites.</p>
      <p><b>It contains the recorded runs that tests use, and these can contain rows of your data.</b> Share it only with people who may see this data.</p>
    </Sheet>
  );
}
