import type { Health } from "@/api/appdb/health";
import { useAppDBHealthSettings } from "@/api/admin/hooks";
import type { Recipients } from "@/api/admin/hooks/settingSections";
import { Part } from "../Part";
import { Button } from "@/components/ui/button";
import { plural } from "@/lib/values";
import { Loaded } from "@/pages/connections/parts";
import { compareNames } from "@/lib/sortByName";
import { listed } from "../words";

const SETTINGS = "/admin/settings/application-databases";

/** "#store-operations and 2 people" */
export function sayTold(to?: Partial<Recipients>): string {
  const { channels = [], people = [], personas = [] } = to ?? {};
  return listed([...channels.map((c) => `#${c}`), ...personas.map((p) => `everyone with the persona ${p}`), ...(people.length ? [people.length === 1 ? "1 person" : plural(people.length, "person", "people")] : [])]);
}

function Told({ to }: { to?: Partial<Recipients> }) {
  const told = sayTold(to);
  const { channels = [], people = [], personas = [] } = to ?? {};
  if (!told) return <p>Nobody is told when a limit is reached. Choose people or a channel.</p>;
  const one = channels.length + people.length === 1 && personas.length === 0;
  return <p>When a limit is reached, {told} {one ? "is" : "are"} told. The limits are the same for all application databases.</p>;
}

/** Who hears of it when a number passes its limit. */
export function AlertsCard({ extensions, go }: Pick<Health, "extensions"> & { go: (path: string) => void }) {
  const limits = useAppDBHealthSettings();
  const names = (extensions ?? []).map((e) => e.name).sort(compareNames);
  return (
    <Part title="Alerts">
      <Loaded from={limits} what="Who is told">{(settings) => <Told to={settings.recipients} />}</Loaded>
      <div><Button variant="outline" onClick={() => go(SETTINGS)}>Alert settings</Button></div>
      {names.length > 0 && <p className="text-xs wrap-anywhere text-muted-foreground">Extensions of this database: {names.join(", ")}</p>}
    </Part>
  );
}
