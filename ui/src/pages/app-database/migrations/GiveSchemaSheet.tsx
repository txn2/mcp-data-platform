import { useState } from "react";
import { Boxes } from "lucide-react";

import { useGiveSchema, useWithoutSchema } from "@/api/appdb/migrations";
import { useApplications } from "@/api/portal/hooks/applications";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import type { PickSource } from "@/lib/picker";
import { Buttons, refusal } from "@/pages/applications/work/buttons";

/** Every application, and why some cannot be chosen: one can have one schema. */
function useSource() {
  const all = useApplications();
  const free = useWithoutSchema();
  const can = new Set((free.data?.items ?? []).map((a) => a.id));
  const failed = all.isError || free.isError;
  const source: PickSource = {
    word: ["application", "applications"], placeholder: "Search applications", whenEmpty: "No applications yet. Create one under Applications first.",
    loading: !failed && (!all.data || !free.data), failed, onRetry: () => { void all.refetch(); void free.refetch(); },
    items: (free.data ? (all.data ?? []) : []).map((a) => ({ id: a.id, name: a.name, detail: a.description, icon: Boxes, reason: can.has(a.id) ? undefined : "Already has a schema" })),
  };
  return { source, nameOf: (id: string) => all.data?.find((a) => a.id === id)?.name ?? id };
}

/** Makes the schema a part of an application, which then may add migrations to it. */
export function GiveSchemaSheet({ name, schema, onClose }: { name: string; schema: string; onClose: () => void }) {
  const [app, setApp] = useState<string | null>(null);
  const { source, nameOf } = useSource();
  const give = useGiveSchema(name, schema);
  return (
    <Sheet
      open
      title="Add the schema to an application"
      about={schema}
      onClose={onClose}
      dirty={app !== null}
      busy={give.isPending}
      onSubmit={() => app && give.mutate({ app, called: nameOf(app) }, { onSuccess: onClose })}
      failure={refusal("The schema could not be added.", give.error)}
      footer={<Buttons onClose={onClose} act="Add schema" busy={give.isPending} doing="Adding…" again={give.isError} />}
    >
      <PickOneField label="Application" required missing="Choose an application." source={source} value={app} onChange={(id) => setApp(id)} help="Each application can have one schema. Applications that already have a schema cannot be selected." />
      <p>The portal creates a database user for the automations of the application. This user can read and change the data in the schema.</p>
    </Sheet>
  );
}
