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
import { AwsFields } from "./AwsFields";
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
      {kind === "mcp" ? <p className="text-muted-foreground">Sent in the header X-API-Key.</p> : (
        <>
          <SegmentField label="Key location" value={inAddress ? "query" : "header"} onChange={(v) => set({ api_key_placement: v === "query" ? "query" : undefined })} options={[{ value: "header", label: "Header" }, { value: "query", label: "URL parameter" }]} />
          {inAddress
            ? <TextOf k="api_key_param" label="Parameter name" required max={100} code help="For example, api_key or key. Keys in a URL can appear in the logs of other servers." />
            : <TextOf k="api_key_header" label="Header name" max={100} code help="Default: X-API-Key." check={wrongHeader} />}
        </>
      )}
    </>
  );
}

const BasicFields = () => (
  <>
    <TextOf k="username" label="Username" required max={300} check={(v) => (v.includes(":") ? "The username cannot contain a colon (:)." : "")} />
    <SecretOf k="password" label="Password" help="Leave empty if the system uses a token as the username." out="Remove password" />
  </>
);

const PathSecret = ({ required }: { required?: boolean }) => (
  <SecretOf
    k="path_secret" label="Secret part of the URL" required={required} out={required ? undefined : "Remove secret part"}
    help="Added to the end of the URL with each call. Enter the URL above without it." check={(v) => (/[\s?#]/.test(v) ? "The value cannot contain spaces, ? or #." : "")}
  />
);

function CertificateFields({ required }: { required?: boolean }) {
  const { config } = useEditor();
  const [certificate, key] = [textOf(config, "mtls_client_cert_pem") !== "", secretAt(config, "mtls_client_key_pem") !== ""];
  return (
    <>
      <CertificateOf k="mtls_client_cert_pem" label="Client certificate" help="PEM format. Choose a file, or paste its text." required={required || key} missing="Enter the certificate." />
      <SecretOf
        k="mtls_client_key_pem" label="Private key" typedOnly lines required={required || certificate} missing="Enter the private key for this certificate." check={wrongKey}
        help="Must match the certificate." out={required ? undefined : "Remove private key"}
      />
    </>
  );
}

const Trusted = () => <CertificateOf k="tls_ca_bundle_pem" label="Trusted certificates (CA)" help="Required only if the other system uses a certificate of a private authority. Public authorities are trusted by default." />;

const FIELDS: Record<Way, React.ReactNode> = {
  none: null,
  bearer: <SecretOf k="credential" label="Token" help="Sent with each call." required />,
  apikey: <ApiKeyFields />,
  basic: <BasicFields />,
  path: <PathSecret required />,
  person: <PersonFields />,
  machine: <MachineFields />,
  google: <GoogleFields />,
  jwt: <JwtFields />,
  hmac: <HmacFields />,
  aws: <AwsFields />,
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
    <FormFold label={mcp ? "Trusted certificates (CA)" : "Also supports a secret URL or a certificate"} open={used}>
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
        label="Authentication" required missing="Choose an authentication method." help="See the API documentation of the other system for the supported methods."
        source={{ word: ["way", "ways"], placeholder: "Search, for example token or certificate", items: waysOf(kind) }} value={way} onChange={(v) => choose(v as Way | null)}
      />
      {way && <div key={way} className="contents">{FIELDS[way]}</div>}
      {way && <Besides key={`besides-${way}`} way={way} />}
      {asked && way && (
        <ConfirmDialog
          open onOpenChange={(open) => !open && setAsked(null)} title={`Change to “${WAYS[asked].name}”?`} confirmLabel="Change" cancelLabel="Cancel"
          description={`The values for “${WAYS[way].name}” are removed${connection ? " when you save. Stored keys and passwords are deleted" : ""}.`}
          onConfirm={() => { setWay(asked); setAsked(null); }}
        />
      )}
    </>
  );
}
