import { useState } from "react";
import { useMutation } from "@tanstack/react-query";

import { apiFetch } from "@/api/admin/client";
import { connectionPath, useConnectionsChanged, type OneConnection } from "@/api/admin/hooks/connectionList";
import { useConnectionSettings, useRemoveUnused, type ConnectionSettings } from "@/api/admin/hooks/connectionPage";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { Person } from "@/components/patterns/Person";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { InnerLink } from "./InnerLink";
import { Beside, Loaded } from "./parts";
import { HIDDEN, sayValue, settingKeys, settingName, settingWord, storedSecret } from "./settingNames";

interface Props {
  connection: OneConnection;
  go: (path: string) => void;
}

const LINES = 4;

function Lines({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  const lines = text.split("\n");
  return (
    <>
      <span className="whitespace-pre-line wrap-anywhere">{(all ? lines : lines.slice(0, LINES)).join("\n")}</span>
      {lines.length > LINES && <Button type="button" variant="link" className="-ml-1 block px-1" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${plural(lines.length, "line")}`}</Button>}
    </>
  );
}

function Value({ name, value, go }: { name: string; value: unknown; go: Props["go"] }) {
  const secret = storedSecret(value);
  if (value === HIDDEN) return <>Set, hidden</>;
  if (secret) return <><InnerLink inText to={`/admin/secrets/${encodeURIComponent(secret)}`} go={go}>{secret}</InnerLink> <span className="text-muted-foreground">a stored secret</span></>;
  if (name === "catalog_id" && typeof value === "string" && value) return <InnerLink to={`/admin/api-catalogs/${encodeURIComponent(value)}`} go={go}>{value}</InnerLink>;
  const said = sayValue(name, value);
  return said ? <Lines text={said} /> : <span className="text-muted-foreground">Not set</span>;
}

/** Said under a value that was saved before there was a limit (#3476). */
const Over = ({ most }: { most?: string }) => (most ? <span className="block text-warn">Above the limit of {most}. The current value still works and is kept.</span> : null);

/** Settings nothing reads any more, and one button that takes them out. */
function Unused({ connection, config }: { connection: OneConnection; config: Record<string, unknown> }) {
  const remove = useRemoveUnused(connection);
  const changed = useConnectionsChanged();
  // Taking them out has no undo of its own. The settings as they were are saved again.
  const back = useMutation({
    mutationFn: () => apiFetch(connectionPath(connection.kind, connection.name), { method: "PUT", body: JSON.stringify({ config, description: connection.description ?? "" }) }),
    onSettled: () => changed(),
    onError: (e) => toast({ text: `The settings could not be restored: ${e.message}` }),
  });
  const keys = connection.unused ?? [];
  if (keys.length === 0) return null;
  const one = keys.length === 1;
  const hidden = keys.some((k) => config[k] === HIDDEN);
  return (
    <Note tone="warn" title={connection.set_in === "file" ? `${plural(keys.length, "setting")} in the configuration file ${one ? "has" : "have"} no effect.` : one ? "1 unused setting is still stored." : `${keys.length} unused settings are still stored.`}>
      The portal does not use {one ? "it" : "them"}: {keys.map((k) => settingWord(connection.kind, k)).join(" and ")}.
      {connection.can_change && (
        <Button
          type="button"
          variant="link"
          className="px-1"
          busy={remove.isPending && "Removing…"}
          onClick={() => remove.mutate(connection.version, {
            onSuccess: () => toast({ text: "The unused settings were removed", undo: hidden ? undefined : () => back.mutate() }),
            onError: (e) => toast({ text: `The settings could not be removed: ${e.message}` }),
          })}
        >
          Remove {one ? "it" : "them"}
        </Button>
      )}
    </Note>
  );
}

type Keeping = NonNullable<ConnectionSettings["call_arguments"]>;

/** Who turned the keeping on or off, and what the records of before and between have. */
function LastChange({ changes }: Pick<Keeping, "changes">) {
  const [before, last] = [changes[changes.length - 2], changes[changes.length - 1]];
  if (!last) return null;
  return (
    <p className="text-muted-foreground">
      Turned {last.kept ? "on" : "off"}{last.by && <> by <Person email={last.by} /></>} <When at={last.at} />.
      {!last.kept && " Earlier calls keep their request data."}
      {last.kept && before && <> Calls from <When at={before.at} /> to <When at={last.at} /> have no request data.</>}
    </p>
  );
}

/** What the records of the calls keep. */
function Kept({ kept: { kept, changes } }: { kept: Keeping }) {
  return (
    <SectionCard title="Call logging">
      <div className="grid gap-1.5">
        <p>{kept ? "Full request: the path, the query, the headers and the body. Secrets are removed." : "Basic: person, time, operation, result and sizes. Request data is not stored."}</p>
        <LastChange changes={changes} />
      </div>
    </SectionCard>
  );
}

function SettingList({ connection, config, go }: Props & { config: Record<string, unknown> }) {
  const keys = settingKeys(connection.kind, config).filter((k) => !connection.unused?.includes(k));
  if (keys.length === 0) return <p>This connection has no settings.</p>;
  return (
    <dl className="grid gap-y-2 md:grid-cols-[minmax(0,15rem)_minmax(0,1fr)] md:gap-x-4">
      {keys.map((k) => (
        <div key={k} className="grid gap-0.5 border-b pb-2 last:border-b-0 md:col-span-2 md:grid-cols-subgrid">
          <dt className="text-muted-foreground">{settingName(connection.kind, k)}{connection.set_in === "file" && <code className="block font-mono text-code">{k}</code>}</dt>
          <dd className="min-w-0"><Value name={k} value={config[k]} go={go} /><Over most={connection.over_limit?.find((o) => o.key === k)?.most} /></dd>
        </div>
      ))}
    </dl>
  );
}

/** The settings of a connection, in the words of its editor. */
export function SettingsTab({ connection, go }: Props) {
  const asked = useConnectionSettings(connection);
  const kept = connection.kind === "api" && asked.data?.call_arguments;
  return (
    <Beside side={<>{kept && <Kept kept={kept} />}<AttributesCard kind="connection" id={connection.id} onNavigate={go} /></>}>
      {asked.data && <Unused connection={connection} config={asked.data.config} />}
      <SectionCard title="Settings"><Loaded from={asked} what="The settings">{({ config }) => <SettingList connection={connection} config={config} go={go} />}</Loaded></SectionCard>
    </Beside>
  );
}
