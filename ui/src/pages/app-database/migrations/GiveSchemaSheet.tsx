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
    word: ["application", "applications"], placeholder: "Search applications", whenEmpty: "There is no application yet. Make one under Applications first.",
    loading: !failed && (!all.data || !free.data), failed, onRetry: () => { void all.refetch(); void free.refetch(); },
    items: (free.data ? (all.data ?? []) : []).map((a) => ({ id: a.id, name: a.name, detail: a.description, icon: Boxes, reason: can.has(a.id) ? undefined : "It has a schema already" })),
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
      failure={refusal("The schema was not added.", give.error)}
      footer={<Buttons onClose={onClose} act="Add schema" busy={give.isPending} doing="Adding…" again={give.isError} />}
    >
      <PickOneField label="Application" required missing="Choose an application." source={source} value={app} onChange={(id) => setApp(id)} help="An application can have one schema. The ones that have one cannot be chosen." />
      <p>The portal then makes a database user for the automations of the application. It can read and change the data of this schema.</p>
    </Sheet>
  );
}
