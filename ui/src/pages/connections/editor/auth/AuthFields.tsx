import { useState } from "react";

import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SegmentField } from "@/components/ui/choice-field";
import { FormFold } from "@/components/ui/form-fold";
import { PickOneField } from "@/components/ui/picker";
import { secretAt, textOf } from "../config";
import { useEditor } from "../context";
import { TextOf } from "../fields";
import { CertificateOf, wrongKey } from "../PemOf";
import { SecretOf } from "../SecretOf";
import { wrongHeader } from "./checks";
import { GoogleFields } from "./GoogleFields";
import { HmacFields } from "./HmacFields";
import { JwtFields } from "./JwtFields";
import { MachineFields, PersonFields } from "./OAuthFields";
import { SessionFields } from "./SessionFields";
import { hasEntries, WAYS, waysOf, type Way } from "./ways";

function ApiKeyFields() {
  const { kind, config, set } = useEditor();
  const inAddress = textOf(config, "api_key_placement") === "query";
  return (
    <>
      <SecretOf k="credential" label="API key" required />
      {kind === "mcp" ? <p className="text-muted-foreground">It is sent in the header X-API-Key.</p> : (
        <>
          <SegmentField label="Sent in" value={inAddress ? "query" : "header"} onChange={(v) => set({ api_key_placement: v === "query" ? "query" : undefined })} options={[{ value: "header", label: "A header" }, { value: "query", label: "The address" }]} />
          {inAddress
            ? <TextOf k="api_key_param" label="Name in the address" required max={100} code help="Such as api_key or key. A key in an address can end up in the records of other servers." />
            : <TextOf k="api_key_header" label="Name of the header" max={100} code help="If empty, X-API-Key." check={wrongHeader} />}
        </>
      )}
    </>
  );
}

const BasicFields = () => (
  <>
    <TextOf k="username" label="User" required max={300} check={(v) => (v.includes(":") ? "The user name cannot have a colon (:)." : "")} />
    <SecretOf k="password" label="Password" help="Some systems need none: they take a token as the user name." out="Take the password out" />
  </>
);

const PathSecret = ({ required }: { required?: boolean }) => (
  <SecretOf
    k="path_secret" label="Secret part of the address" required={required} out={required ? undefined : "Take the secret part out"}
    help="It is added to the end of the address at each call. Give the address above without it." check={(v) => (/[\s?#]/.test(v) ? "It cannot have a space, ? or #." : "")}
  />
);

function CertificateFields({ required }: { required?: boolean }) {
  const { config } = useEditor();
  const [certificate, key] = [textOf(config, "mtls_client_cert_pem") !== "", secretAt(config, "mtls_client_key_pem") !== ""];
  return (
    <>
      <CertificateOf k="mtls_client_cert_pem" label="Certificate" help="In PEM form. Choose a file, or paste its text." required={required || key} missing="Enter the certificate." />
      <SecretOf
        k="mtls_client_key_pem" label="Private key" typedOnly lines required={required || certificate} missing="Enter the private key that belongs to the certificate." check={wrongKey}
        help="It has to belong to the certificate." out={required ? undefined : "Take the private key out"}
      />
    </>
  );
}

const Trusted = () => <CertificateOf k="tls_ca_bundle_pem" label="Certificates to trust" help="Only when the other system uses a certificate of a private authority. The usual public ones are trusted anyway." />;

const FIELDS: Record<Way, React.ReactNode> = {
  none: null,
  bearer: <SecretOf k="credential" label="Token" help="It is sent with each call." required />,
  apikey: <ApiKeyFields />,
  basic: <BasicFields />,
  path: <PathSecret required />,
  person: <PersonFields />,
  machine: <MachineFields />,
  google: <GoogleFields />,
  jwt: <JwtFields />,
  hmac: <HmacFields />,
  cert: <CertificateFields required />,
  session: <SessionFields />,
};

/** What some systems ask for besides the sign-in itself. */
function Besides({ way }: { way: Way }) {
  const { kind, config } = useEditor();
  const mcp = kind === "mcp";
  if (way === "cert") return <Trusted />;
  const used = ["path_secret", "mtls_client_cert_pem", "mtls_client_key_pem", "tls_ca_bundle_pem"].some((k) => k in config && !(k === "path_secret" && way === "path"));
  return (
    <FormFold label={mcp ? "Certificates to trust" : "Also a secret address or a certificate"} open={used}>
      {!mcp && way !== "path" && <PathSecret />}
      {!mcp && <CertificateFields />}
      <Trusted />
    </FormFold>
  );
}

/** How a system that is called over the web is signed in to (#3471): the way first, then what it needs. */
export function AuthFields() {
  const { kind, connection, config, way, setWay } = useEditor();
  const [asked, setAsked] = useState<Way | null>(null);
  const choose = (next: Way | null) => {
    if (!next || next === way) return;
    if (way && hasEntries(config, way, kind)) setAsked(next);
    else setWay(next);
  };
  return (
    <>
      <PickOneField
        label="Signs in with" required missing="Choose how it signs in." help="Look at what the other system gave you, or asks for on its page for developers."
        source={{ word: ["way", "ways"], placeholder: "Search, for example token or certificate", items: waysOf(kind) }} value={way} onChange={(v) => choose(v as Way | null)}
      />
      {way && <div key={way} className="contents">{FIELDS[way]}</div>}
      {way && <Besides key={`besides-${way}`} way={way} />}
      {asked && way && (
        <ConfirmDialog
          open onOpenChange={(open) => !open && setAsked(null)} title={`Change to “${WAYS[asked].name}”?`} confirmLabel="Change it" cancelLabel="Keep it"
          description={`What was entered for “${WAYS[way].name}” is removed${connection ? " when you save. A stored key or password is then gone" : ""}.`}
          onConfirm={() => { setWay(asked); setAsked(null); }}
        />
      )}
    </>
  );
}
