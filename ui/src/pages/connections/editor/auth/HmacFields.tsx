import { useState } from "react";

import { ListField } from "@/components/ui/choice-field";
import { CodeBlock } from "@/components/ui/code";
import { FormFold } from "@/components/ui/form-fold";
import { textOf } from "../config";
import { useEditor } from "../context";
import { ListOf, TextOf } from "../fields";
import { SecretOf } from "../SecretOf";
import { exampleOf, SYSTEM_NAMES, signingNow, signingOf, signsId, signsTime, type Signing } from "./hmac";
import { wrongHeader } from "./checks";

const SIGNED = [["body", "Body"], ["timestamp.body", "Timestamp and body"], ["id.timestamp.body", "ID, timestamp and body"]] as const;
const isNamed = (signed: string) => SIGNED.some(([v]) => v === signed);

/** What is signed: as the system does, one of three usual ways, or a text of its own. */
function SignedFields({ usual }: { usual: Signing }) {
  const { config, set } = useEditor();
  const signed = textOf(config, "hmac_signed");
  const [own, setOwn] = useState(signed !== "" && !isNamed(signed));
  const choose = (v: string) => {
    setOwn(v === "own");
    set({ hmac_signed: v === "same" ? undefined : v === "own" ? (isNamed(usual.signed) ? "{timestamp}.{body}" : usual.signed) : v });
  };
  return (
    <>
      <ListField
        label="Signed content" value={own ? "own" : signed || "same"} onChange={choose}
        options={[{ value: "same", label: "Default of the signature format" }, ...SIGNED.map(([value, label]) => ({ value, label })), { value: "own", label: "Custom" }]}
      />
      {own && (
        <TextOf
          k="hmac_signed" label="Format of the signed content" required max={300} code help="{id}, {timestamp} and {body} are replaced in each request."
          check={(v) => (v.includes("{body}") ? "" : "{body} is required. Otherwise the content is not protected.")}
        />
      )}
    </>
  );
}

function HeaderText({ usual }: { usual: Signing }) {
  const { config } = useEditor();
  return (
    <>
      {!textOf(config, "hmac_header_pattern") && <TextOf k="hmac_prefix" label="Signature prefix" max={100} code help={usual.prefix ? `Default: ${usual.prefix}` : "Default: none."} />}
      {!usual.prefix && !textOf(config, "hmac_prefix") && (
        <TextOf
          k="hmac_header_pattern" label="Header format" max={300} code
          help="Required only if the header contains more than a prefix and the signature, such as t={timestamp},v1={signature}." check={(v) => (v.includes("{signature}") ? "" : "{signature} is required.")}
        />
      )}
    </>
  );
}

function TimeAndId({ usual }: { usual: Signing }) {
  const { config } = useEditor();
  const { signed, pattern } = signingNow(config);
  const sentInHeader = pattern.includes("{timestamp}");
  return (
    <>
      {signsTime(signed) && !sentInHeader && (
        <TextOf
          k="hmac_timestamp_header" label="Timestamp header" max={100} required={!usual.timeHeader} missing="Enter the timestamp header. The timestamp is part of the signed content and must be sent."
          help={usual.timeHeader ? `Default: ${usual.timeHeader}.` : "The timestamp is part of the signed content and must be sent."} check={wrongHeader}
        />
      )}
      {signsTime(signed) && <ListOf k="hmac_timestamp_unit" label="Timestamp unit" options={[["", "Seconds"], ["milliseconds", "Milliseconds"]]} />}
      {signsId(signed) && (
        <TextOf
          k="hmac_id_header" label="ID header" max={100} required={!usual.idHeader} missing="Enter the ID header. The ID is part of the signed content and must be sent."
          help={usual.idHeader ? `Default: ${usual.idHeader}.` : "The ID is part of the signed content and must be sent."} check={wrongHeader}
        />
      )}
    </>
  );
}

/** Each request is signed with a secret, the way the other system checks it. */
export function HmacFields() {
  const { config } = useEditor();
  const system = textOf(config, "hmac_preset");
  const usual = signingOf(system);
  const fixed = system === "stripe" || system === "teams";
  return (
    <>
      <SecretOf k="credential" label="Signing secret" help="The other system uses this secret to verify each request." required />
      <ListOf k="hmac_preset" label="Signature format" options={SYSTEM_NAMES} />
      <FormFold label="More settings">
        <TextOf k="hmac_signature_header" label="Signature header" max={100} help={`Default: ${usual.header}.`} check={wrongHeader} />
        {!fixed && <HeaderText usual={usual} />}
        <SignedFields usual={usual} />
        <ListOf k="hmac_encoding" label="Signature encoding" options={[["", "Default of the signature format"], ["hex", "Hex"], ["base64", "Base64"]]} />
        <ListOf k="hmac_algorithm" label="Algorithm" options={[["", "SHA-256"], ["sha512", "SHA-512"], ["sha1", "SHA-1 (outdated)"]]} />
        <TimeAndId usual={usual} />
        <ListOf k="hmac_secret_encoding" label="Secret encoding" options={[["", system === "teams" ? "Base64 (Microsoft Teams)" : "Plain text"], ["base64", "Base64"]]} />
      </FormFold>
      <CodeBlock title="Example request" text={exampleOf(config)} />
    </>
  );
}
