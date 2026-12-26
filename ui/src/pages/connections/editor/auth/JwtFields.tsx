import { JsonBlock } from "@/components/ui/json";
import { FormFold } from "@/components/ui/form-fold";
import { secondsOf, textOf, withValues } from "../config";
import { useEditor } from "../context";
import { LengthOf, ListOf, TextOf } from "../fields";
import { wrongKey } from "../PemOf";
import { SecretOf } from "../SecretOf";

const LIFE = 300;
const EARLIER = 30;

const ALGORITHMS = [["HS256", "A shared secret (HS256)"], ["RS256", "An RSA key (RS256)"], ["ES256", "An elliptic curve key (ES256)"]] as const;

/** The key a token is signed with, and what the token says. */
export function ClaimFields({ address }: { /** What the audience is when it is left empty. */ address: string }) {
  const { config, replace } = useEditor();
  const shared = textOf(config, "jwt_algorithm") === "HS256";
  const named = textOf(config, "jwt_issuer").trim() !== "" || textOf(config, "jwt_subject").trim() !== "";
  // A key of one kind cannot sign the other way.
  const change = (algorithm: string) => {
    const other = (algorithm === "HS256") !== shared;
    replace(withValues(config, { jwt_algorithm: algorithm, ...(other ? { jwt_client_secret: undefined, jwt_private_key_pem: undefined } : {}) }));
  };
  return (
    <>
      <ListOf k="jwt_algorithm" label="Signed with" options={ALGORITHMS} onChange={change} />
      {shared
        ? <SecretOf key="shared" k="jwt_client_secret" label="Shared secret" required typedOnly />
        : <SecretOf key="key" k="jwt_private_key_pem" label="Private key" required typedOnly lines help="In PEM form. It starts with -----BEGIN PRIVATE KEY-----." check={wrongKey} />}
      <TextOf k="jwt_issuer" label="Issuer (iss)" max={300} help="Often the client ID. The issuer or the subject is needed." required={!named} missing="Enter an issuer or a subject." />
      <TextOf k="jwt_subject" label="Subject (sub)" max={300} help="The user or service that the token is for." />
      <TextOf k="jwt_audience" label="Audience (aud)" max={300} help={`Leave empty to use the ${address}. It has to be exactly what the other system expects, also the slash at the end.`} />
    </>
  );
}

/** What few systems ask for in a token. */
export function MoreClaims() {
  const { config } = useEditor();
  const life = secondsOf(config.jwt_token_lifetime) ?? LIFE;
  return (
    <>
      <TextOf k="jwt_key_id" label="Key ID (kid)" max={200} help="Only when the other system knows several of your keys." />
      <LengthOf k="jwt_token_lifetime" label="A token works for" units={["s", "m"]} min={31} max={86_400} example="5 minutes" help="If empty, 5 minutes. Not longer than the other system allows." />
      <LengthOf
        k="jwt_issued_at_skew" label="Start it earlier by" units={["s", "m"]} min={0} max={86_400} example="30 seconds" help="If empty, 30 seconds. It helps when two clocks differ."
        also={(v) => (v >= life ? "It has to be shorter than the time that a token works." : "")}
      />
    </>
  );
}

/** What a token says, with the settings as they are now. */
function claimsOf(config: ReturnType<typeof useEditor>["config"], address: string) {
  const text = (key: string) => textOf(config, key).trim();
  const life = secondsOf(config.jwt_token_lifetime) ?? LIFE;
  const start = Math.floor(Date.now() / 60_000) * 60 - (secondsOf(config.jwt_issued_at_skew) ?? EARLIER);
  return withValues({}, { iss: text("jwt_issuer"), sub: text("jwt_subject"), aud: text("jwt_audience") || address || "(the address of this connection)", iat: start, exp: start + life });
}

export function JwtFields() {
  const { config } = useEditor();
  return (
    <>
      <ClaimFields address="address of this connection" />
      <FormFold label="More settings"><MoreClaims /></FormFold>
      <FormFold label="What a token says"><JsonBlock title="What a token says" value={claimsOf(config, textOf(config, "base_url") || textOf(config, "endpoint_url"))} /></FormFold>
    </>
  );
}
