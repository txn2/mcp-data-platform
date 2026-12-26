import { useState } from "react";

import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { FormFold } from "@/components/ui/form-fold";
import { Note } from "@/components/ui/say";
import { toast } from "@/lib/toast";
import { secretAt, textOf } from "../config";
import { useEditor } from "../context";
import { Group, LengthOf, NumberOf, TextOf, YesOf } from "../fields";
import { CertificateOf, wrongKey } from "../PemOf";
import { SecretOf } from "../SecretOf";
import { pastedDatabase, pastedHost, wrongHost } from "./hosts";

const CHECKED = "verify-full";
const CERTIFICATES = ["tls_ca_bundle_pem", "mtls_client_cert_pem", "mtls_client_key_pem"];

function Where() {
  const { set } = useEditor();
  const take = (text: string) => {
    const whole = pastedDatabase(text);
    if (whole) {
      const { host, port, ...rest } = whole;
      set({ host, port, ...Object.fromEntries(Object.entries(rest).filter(([, v]) => v !== undefined)) });
      toast({ text: "The fields are filled in from the address." });
      return;
    }
    const pasted = pastedHost(text);
    if (pasted) set({ host: pasted.host, port: pasted.port });
  };
  return (
    <Group title="Where it is">
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-5 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
        <TextOf k="host" label="Host" required max={253} missing="Type a host, such as db.example.com." help="You can paste postgresql://… here. The other fields are then filled in." onLeave={take} check={wrongHost} />
        <NumberOf k="port" label="Port" plain min={1} max={65_535} help="If empty, 5432." />
      </div>
      <TextOf k="database" label="Database" required max={63} help="It cannot be the database that the portal itself uses." />
    </Group>
  );
}

/** The passwords of the roles that personas use. They are set over the API, and asked for here when they would go to another server. */
function RolePasswords() {
  const { start, again } = useEditor();
  const asked = Object.keys((start.persona_role_passwords ?? {}) as Record<string, string>).filter((persona) => again(`persona_role_passwords.${persona}`));
  return asked.map((persona) => <SecretOf key={persona} k={`persona_role_passwords.${persona}`} label={`Password of the role for ${persona}`} required typedOnly />);
}

function ClientCertificate() {
  const { config, set } = useEditor();
  const [out, setOut] = useState(0);
  const [certificate, key] = [textOf(config, "mtls_client_cert_pem") !== "", secretAt(config, "mtls_client_key_pem") !== ""];
  const takeOut = () => {
    const was = { mtls_client_cert_pem: config.mtls_client_cert_pem, mtls_client_key_pem: config.mtls_client_key_pem };
    set({ mtls_client_cert_pem: undefined, mtls_client_key_pem: undefined });
    setOut(out + 1);
    toast({ text: "The certificate and the key are taken out. They are gone after you save.", undo: () => set(was) });
  };
  return (
    <>
      <CertificateOf k="mtls_client_cert_pem" label="Client certificate" help="Only if the server asks for one." required={key} missing="Enter the certificate that belongs to the private key, or take both out." />
      <SecretOf key={out} k="mtls_client_key_pem" label="Private key of the client certificate" typedOnly lines required={certificate} missing="Enter the private key that belongs to the certificate, or take both out." check={wrongKey} />
      {(certificate || key) && <Button type="button" variant="link" className="justify-self-start px-0" onClick={takeOut}>Take the certificate and the key out</Button>}
    </>
  );
}

function Encryption() {
  const { config, set } = useEditor();
  const [held, setHeld] = useState<Record<string, unknown> | null>(null);
  const mode = textOf(config, "sslmode") || CHECKED;
  const certificates = CERTIFICATES.some((k) => k in config);
  const change = (next: string) => {
    // Without encryption the server takes no certificates. They come back with another choice.
    if (next === "disable") setHeld(Object.fromEntries(CERTIFICATES.map((k) => [k, config[k]])));
    set({ sslmode: next, ...(next === "disable" ? Object.fromEntries(CERTIFICATES.map((k) => [k, undefined])) : mode === "disable" ? held : {}) });
  };
  return (
    <Group title="Encryption">
      <RadioField
        label="The connection is" value={mode} onChange={change}
        options={[
          { value: CHECKED, label: "Encrypted, and the server is checked", help: "Its certificate has to be valid and name this host." },
          { value: "verify-ca", label: "Encrypted, and only the certificate is checked", help: "For a server that is reached under another name." },
          { value: "require", label: "Encrypted, without a check", help: "Somebody in the network could pretend to be the server." },
          { value: "disable", label: "Not encrypted", help: "Everything can be read in the network, the data too." },
        ]}
      />
      {mode === "disable"
        ? held && Object.values(held).some(Boolean) && <Note tone="warn">The certificates and the private key are taken out when you save.</Note>
        : <FormFold label="Certificates" about="Only for a private authority, or a server that asks for one." open={certificates}>
            <CertificateOf k="tls_ca_bundle_pem" label="Certificates to trust" help="The certificate of the authority that made the certificate of the server. The usual public ones are trusted anyway." />
            <ClientCertificate />
          </FormFold>}
    </Group>
  );
}

const USUAL_POOL = 5;

/** How many connections the database has to allow in all. */
function Pool() {
  const { config, servers } = useEditor();
  const most = typeof config.max_conns === "number" ? config.max_conns : USUAL_POOL;
  if (servers < 1 || most < 1 || most > 100 || most % 1 !== 0) return null;
  return <p className="-mt-3 text-xs text-muted-foreground">{servers === 1 ? `The portal runs on 1 server, so it can use up to ${most} connections.` : `The portal runs on ${servers} servers, so it can use up to ${servers * most} connections.`}</p>;
}

/** The settings of the database of one application (#3474). */
export function DatabaseFields() {
  return (
    <>
      <Where />
      <Group title="Sign-in">
        <TextOf k="user" label="User" required max={63} help="Automations can do only what this user may do." />
        <SecretOf k="password" label="Password" out="Take the password out" />
        <RolePasswords />
      </Group>
      <Encryption />
      <Group title="What is allowed">
        <YesOf k="read_only" label="Only reading" help="Automations can read but not change data. Migrations cannot be applied either." />
        <LengthOf k="statement_timeout" label="Longest query" units={["s", "m"]} min={1} max={600} example="30 seconds" help="If empty, 30 seconds. At most 10 minutes. An automation can set a shorter time, not a longer one." />
        <NumberOf k="max_rows" label="Most rows in one result" min={1} max={100_000} help="If empty, 1,000. At most 100,000." />
        <NumberOf k="max_conns" label="Most connections at the same time" min={1} max={100} help="For each server of the portal. If empty, 5. At most 100." />
        <Pool />
      </Group>
    </>
  );
}
