import { useState } from "react";
import { Database, Table } from "lucide-react";

import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { FormFold } from "@/components/ui/form-fold";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import type { PickItem, PickSource } from "@/lib/picker";
import { sayCount } from "@/lib/values";
import { toast } from "@/lib/toast";
import { secretAt, textOf } from "../config";
import { useEditor } from "../context";
import { Group, LengthOf, NumberOf, TextOf, YesOf } from "../fields";
import { SecretOf } from "../SecretOf";
import { pastedHost, wrongHost } from "./hosts";

type Encryption = "on" | "any" | "off";
const encryptionOf = (config: { ssl?: unknown; ssl_verify?: unknown }): Encryption => (config.ssl !== true ? "off" : config.ssl_verify === false ? "any" : "on");
const SAVED: Record<Encryption, { ssl?: boolean; ssl_verify?: boolean }> = { on: { ssl: true, ssl_verify: undefined }, any: { ssl: true, ssl_verify: false }, off: { ssl: undefined, ssl_verify: undefined } };

const NO_PLAIN_PASSWORD = "Passwords require TLS. Choose one of the first two options, or remove the password.";

function Where() {
  const { config, set } = useEditor();
  const encryption = encryptionOf(config);
  const take = (text: string) => {
    const pasted = pastedHost(text);
    if (!pasted) return;
    const plain = pasted.scheme === "http";
    set({ host: pasted.host, port: pasted.port, ...(pasted.scheme ? SAVED[plain ? "off" : encryption === "off" ? "on" : encryption] : {}) });
    toast({ text: plain ? "“None” was selected because the address starts with http://." : "The host and the port were filled in from the address." });
  };
  const password = secretAt(config, "password") !== "";
  return (
    <Group title="Server">
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-5 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
        <TextOf k="host" label="Host" required max={253} missing="Enter a host, such as trino.example.com." help="You can paste a full address. The port is filled in from it." onLeave={take} check={wrongHost} />
        <NumberOf k="port" label="Port" plain min={1} max={65_535} help={`Default: ${encryption === "off" ? "8080" : "443"}.`} />
      </div>
      <RadioField
        label="Encryption" value={encryption} onChange={(v) => set(SAVED[v])} check={(v) => (v === "off" && password ? NO_PLAIN_PASSWORD : "")}
        options={[
          { value: "on", label: "TLS, verify certificate", help: "Recommended." },
          { value: "any", label: "TLS, no verification", help: "For servers with a self-signed certificate. The identity of the server is not checked." },
          { value: "off", label: "None", help: "Queries and results are sent unencrypted. Passwords cannot be used." },
        ]}
      />
    </Group>
  );
}

const NAME = /^[\w$-]+$/;
const named = (icon: PickItem["icon"]) => (name: string): PickItem => ({ id: name, name, icon });

function nameSource(word: [string, string], names: string[] | undefined, icon: PickItem["icon"]): PickSource {
  const item = named(icon);
  return {
    word, placeholder: `Choose or enter a ${word[0]}`, items: (names ?? []).map(item), oneWord: true,
    accept: (text) => (NAME.test(text.trim()) ? { ...item(text.trim()), detail: "Entered" } : null), whenEmpty: `Enter the name of the ${word[0]}.`,
  };
}

/** Choosing another catalog takes the schema out, because it belongs to the old one. Going back brings it back. */
function useCatalog() {
  const { config, names, check, set } = useEditor();
  const [out, setOut] = useState<{ catalog: string; schema: string } | null>(null);
  const [catalog, schema] = [textOf(config, "catalog"), textOf(config, "schema")];
  const change = (next: string | null) => {
    const back = !schema && next === out?.catalog ? out.schema : undefined;
    if (back) setOut(null);
    else if (schema && next !== catalog) setOut({ catalog, schema });
    set({ catalog: next, schema: back });
    // The schemas are listed only for the catalog that is set.
    if (names?.catalogs && next) check({ catalog: next, schema: back });
  };
  const choose = (next: string | null) => { setOut(null); set({ schema: next }); };
  return { catalog, schema, out: catalog && !schema ? out : null, change, choose, names };
}

/** What a query uses when it names no catalog or schema. Their names are known after a check. */
function Usual() {
  const { catalog, schema, out, change, choose, names } = useCatalog();
  return (
    <Group title="Defaults for queries">
      <PickOneField label="Catalog" help="This is not a limit. Queries can use every catalog that the user can read." source={nameSource(["catalog", "catalogs"], names?.catalogs, Database)} known={catalog ? [named(Database)(catalog)] : []} value={catalog || null} onChange={change} />
      {catalog && <PickOneField label="Schema" source={nameSource(["schema", "schemas"], names?.schemas, Table)} known={schema ? [named(Table)(schema)] : []} value={schema || null} onChange={choose} />}
      {out && (
        <Note>
          The schema {out.schema} was removed because it is part of {out.catalog}.{" "}
          <Button type="button" variant="link" className="px-0" onClick={() => change(out.catalog)}>Restore {out.catalog} and {out.schema}</Button>
        </Note>
      )}
      <Names />
    </Group>
  );
}

function Names() {
  const { names } = useEditor();
  if (names?.error) return <Note tone="warn">The names could not be loaded from the server. You can enter one.</Note>;
  if (names?.catalogs) return null;
  return <p className="text-xs text-muted-foreground">Select “Test connection” to list the names here, or enter one.</p>;
}

/** A connection of before takes what it does not say from the default one. */
function FromDefault() {
  const { connection, config, set } = useEditor();
  if (!connection || connection.default || config.standalone === true) return null;
  const empty = [["user", "user"], ["password", "password"], ["catalog", "catalog"], ["schema", "schema"]].filter(([k]) => !textOf(config, k ?? "")).map(([, word]) => word);
  if (empty.length === 0) return null;
  return (
    <Note title="Empty fields use the settings of the default Trino connection.">
      This applies to: {empty.join(", ")}.{" "}
      <Button type="button" variant="link" className="px-0" onClick={() => set({ standalone: true })}>Do not use its settings</Button>
    </Note>
  );
}

const MOST = 10_000;

/** The settings of a Trino connection (#3472). */
export function TrinoFields() {
  const { connection, config } = useEditor();
  const most = typeof config.max_limit === "number" ? config.max_limit : MOST;
  return (
    <>
      <Where />
      <Group title="Sign-in">
        <TextOf k="user" label="Username" required={!connection || connection.default || config.standalone === true} max={200} help="All queries run as this user and have the permissions of this user." />
        <SecretOf k="password" label="Password" help="Leave empty if the server does not require a password." out="Remove password" />
        <FromDefault />
      </Group>
      <Usual />
      <Group title="Permissions">
        <YesOf k="read_only" label="Read-only" help="Queries that change data or tables are rejected for everyone." />
        <FormFold label="More settings">
          <NumberOf k="default_limit" label="Default row limit" min={1} max={1e9} help="The limit for queries without a LIMIT. Default: 1,000." also={(n) => (n > most ? `This is higher than the maximum rows (${sayCount(most)}).` : "")} />
          <NumberOf k="max_limit" label="Maximum rows" min={1} max={1e9} help="Default: 10,000." />
          <LengthOf k="timeout" label="Query timeout" units={["s", "m"]} min={1} max={86_400} example="2 minutes" help="Default: 2 minutes." />
        </FormFold>
      </Group>
    </>
  );
}
