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

const SIGNED = [["body", "The body"], ["timestamp.body", "The time and the body"], ["id.timestamp.body", "An ID, the time and the body"]] as const;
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
        label="What is signed" value={own ? "own" : signed || "same"} onChange={choose}
        options={[{ value: "same", label: "As the system above" }, ...SIGNED.map(([value, label]) => ({ value, label })), { value: "own", label: "Something else" }]}
      />
      {own && (
        <TextOf
          k="hmac_signed" label="Text that is signed" required max={300} code help="{id}, {timestamp} and {body} are filled in at each request."
          check={(v) => (v.includes("{body}") ? "" : "It needs {body}, or the content is not protected.")}
        />
      )}
    </>
  );
}

function HeaderText({ usual }: { usual: Signing }) {
  const { config } = useEditor();
  return (
    <>
      {!textOf(config, "hmac_header_pattern") && <TextOf k="hmac_prefix" label="Text before the signature" max={100} code help={usual.prefix ? `If empty, ${usual.prefix}` : "If empty, none."} />}
      {!usual.prefix && !textOf(config, "hmac_prefix") && (
        <TextOf
          k="hmac_header_pattern" label="Whole text of the header" max={300} code
          help="Only when it has more than a start and the signature, such as t={timestamp},v1={signature}." check={(v) => (v.includes("{signature}") ? "" : "It needs {signature}.")}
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
          k="hmac_timestamp_header" label="Header with the time" max={100} required={!usual.timeHeader} missing="Enter the header with the time. It is signed, so it has to be sent."
          help={usual.timeHeader ? `If empty, ${usual.timeHeader}.` : "The time is signed, so it has to be sent."} check={wrongHeader}
        />
      )}
      {signsTime(signed) && <ListOf k="hmac_timestamp_unit" label="The time is in" options={[["", "Seconds"], ["milliseconds", "Milliseconds"]]} />}
      {signsId(signed) && (
        <TextOf
          k="hmac_id_header" label="Header with the ID" max={100} required={!usual.idHeader} missing="Enter the header with the ID. It is signed, so it has to be sent."
          help={usual.idHeader ? `If empty, ${usual.idHeader}.` : "The ID is signed, so it has to be sent."} check={wrongHeader}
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
      <SecretOf k="credential" label="Signing secret" help="The other system checks each request with it." required />
      <ListOf k="hmac_preset" label="Sign as this system does" options={SYSTEM_NAMES} />
      <FormFold label="More settings">
        <TextOf k="hmac_signature_header" label="Header with the signature" max={100} help={`If empty, ${usual.header}.`} check={wrongHeader} />
        {!fixed && <HeaderText usual={usual} />}
        <SignedFields usual={usual} />
        <ListOf k="hmac_encoding" label="The signature is written in" options={[["", "As the system above"], ["hex", "Hex"], ["base64", "Base64"]]} />
        <ListOf k="hmac_algorithm" label="Method" options={[["", "SHA-256"], ["sha512", "SHA-512"], ["sha1", "SHA-1 (old)"]]} />
        <TimeAndId usual={usual} />
        <ListOf k="hmac_secret_encoding" label="The secret is written in" options={[["", system === "teams" ? "Base64, as Microsoft Teams gives it" : "As it is"], ["base64", "Base64"]]} />
      </FormFold>
      <CodeBlock title="Example of what is sent" text={exampleOf(config)} />
    </>
  );
}
