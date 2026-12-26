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
      toast({ text: "The fields were filled in from the address." });
      return;
    }
    const pasted = pastedHost(text);
    if (pasted) set({ host: pasted.host, port: pasted.port });
  };
  return (
    <Group title="Server">
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-5 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
        <TextOf k="host" label="Host" required max={253} missing="Enter a host, such as db.example.com." help="You can paste a postgresql://… address to fill in the other fields." onLeave={take} check={wrongHost} />
        <NumberOf k="port" label="Port" plain min={1} max={65_535} help="Default: 5432." />
      </div>
      <TextOf k="database" label="Database" required max={63} help="The database of the portal itself cannot be used." />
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
    toast({ text: "The certificate and the key were removed. They are deleted when you save.", undo: () => set(was) });
  };
  return (
    <>
      <CertificateOf k="mtls_client_cert_pem" label="Client certificate" help="Required only if the server asks for a client certificate." required={key} missing="Enter the certificate for this private key, or remove both." />
      <SecretOf key={out} k="mtls_client_key_pem" label="Private key of the client certificate" typedOnly lines required={certificate} missing="Enter the private key for this certificate, or remove both." check={wrongKey} />
      {(certificate || key) && <Button type="button" variant="link" className="justify-self-start px-0" onClick={takeOut}>Remove certificate and key</Button>}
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
        label="Encryption" value={mode} onChange={change}
        options={[
          { value: CHECKED, label: "TLS, verify certificate and host name", help: "The certificate must be valid and match this host." },
          { value: "verify-ca", label: "TLS, verify certificate only", help: "For servers that are reached under a different name." },
          { value: "require", label: "TLS, no verification", help: "The identity of the server is not checked." },
          { value: "disable", label: "None", help: "All data is sent unencrypted." },
        ]}
      />
      {mode === "disable"
        ? held && Object.values(held).some(Boolean) && <Note tone="warn">The certificates and the private key are removed when you save.</Note>
        : <FormFold label="Certificates" about="Required only for a private certificate authority, or if the server asks for a client certificate." open={certificates}>
            <CertificateOf k="tls_ca_bundle_pem" label="Trusted certificates (CA)" help="The certificate of the authority that issued the server certificate. Public authorities are trusted by default." />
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
  return <p className="-mt-3 text-xs text-muted-foreground">{servers === 1 ? `The portal runs on 1 server and can use up to ${most} connections.` : `The portal runs on ${servers} servers and can use up to ${servers * most} connections.`}</p>;
}

/** The settings of the database of one application (#3474). */
export function DatabaseFields() {
  return (
    <>
      <Where />
      <Group title="Sign-in">
        <TextOf k="user" label="Username" required max={63} help="Automations have the permissions of this user." />
        <SecretOf k="password" label="Password" out="Remove password" />
        <RolePasswords />
      </Group>
      <Encryption />
      <Group title="Permissions">
        <YesOf k="read_only" label="Read-only" help="Automations can read but not change data. Migrations cannot be applied." />
        <LengthOf k="statement_timeout" label="Query timeout" units={["s", "m"]} min={1} max={600} example="30 seconds" help="Default: 30 seconds. Maximum: 10 minutes. Automations can set a shorter timeout." />
        <NumberOf k="max_rows" label="Maximum rows" min={1} max={100_000} help="Default: 1,000. Maximum: 100,000." />
        <NumberOf k="max_conns" label="Maximum connections" min={1} max={100} help="Per server of the portal. Default: 5. Maximum: 100." />
        <Pool />
      </Group>
    </>
  );
}
