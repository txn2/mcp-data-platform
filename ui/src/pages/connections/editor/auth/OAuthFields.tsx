import { RadioField } from "@/components/ui/choice-field";
import { CopyLine } from "@/components/ui/code";
import { FormFold } from "@/components/ui/form-fold";
import { secretAt, textOf, withSecret, without, withValues } from "../config";
import { useEditor } from "../context";
import { LengthOf, ListOf, TextOf, YesOf } from "../fields";
import { SecretOf } from "../SecretOf";
import { tidyRights, wrongAddress } from "./checks";
import { ClaimFields, MoreClaims } from "./JwtFields";

function Rights({ help = "Also called scopes. Several are separated by spaces." }: { help?: string }) {
  const { set } = useEditor();
  return <TextOf k="oauth_scope" label="Rights to ask for" max={1000} help={help} onLeave={(v) => set({ oauth_scope: tidyRights(v) })} />;
}
const TokenAddress = () => <TextOf k="oauth_token_url" label="Token address" required max={300} help="Where the portal gets its access token. Also called token URL." check={(v) => wrongAddress(v, "in the fields for it")} />;
const Style = () => <ListOf k="oauth_endpoint_auth_style" label="The client secret is sent" help="Change it only when the other system asks for it." options={[["", "In a header (usual)"], ["params", "In the text of the request"]]} />;
const Lifetime = () => <LengthOf k="oauth_token_lifetime" label="An access token works for" units={["s", "m", "h"]} min={1} max={86_400 * 365} example="15 minutes" help="Only used when the other system does not say it. If empty, 15 minutes." />;

const REGISTERED = ["oauth_registration", "oauth_registration_details", "oauth_registration_access_token"];
const OF_CLIENT = ["oauth_authorization_url", "oauth_token_url", "oauth_client_id", "oauth_client_secret", "oauth_endpoint_auth_style", "oauth_prompt"];

/** An MCP server can take the portal by itself. Then there is nothing to copy. */
function WhoRegisters() {
  const { config, start, replace } = useEditor();
  const choose = (how: string) => {
    if (how === "auto") replace({ ...without(config, OF_CLIENT), oauth_registration: "automatic" });
    // What was saved for an app of one's own comes back with the choice.
    else replace({ ...without(config, REGISTERED), ...Object.fromEntries(OF_CLIENT.filter((k) => k in start && start.oauth_registration !== "automatic").map((k) => [k, start[k]])) });
  };
  return (
    <RadioField
      label="The app at the other system" value={config.oauth_registration === "automatic" ? "auto" : "own"} onChange={choose}
      options={[
        { value: "auto", label: "The portal registers itself", help: "Nothing to copy. When you save, it finds the sign-in of the server from its address." },
        { value: "own", label: "I registered it myself", help: "You have a client ID and a secret." },
      ]}
    />
  );
}

const PROMPTS = [["", "The other system decides"], ["login", "Always ask for the password"], ["consent", "Always ask for agreement"], ["select_account", "Always ask which account"], ["none", "Never ask, and fail if something is needed"]] as const;

/** Someone signs in once on the page of the other system. */
export function PersonFields() {
  const { kind, config, redirectUrl } = useEditor();
  const mcp = kind === "mcp";
  if (mcp && config.oauth_registration === "automatic") return <><WhoRegisters /><Rights help="Also called scopes. Leave empty to ask for what the server suggests." /></>;
  return (
    <>
      {mcp && <WhoRegisters />}
      <CopyLine title="Address to register" help="The other system asks for it when you register the app. Also called redirect or callback URL. It has to be exactly this." text={redirectUrl} />
      <TextOf k="oauth_client_id" label="Client ID" required={mcp} max={300} help={mcp ? undefined : "You can save without it and enter it when the app is registered."} />
      <SecretOf k="oauth_client_secret" label="Client secret" required={mcp} />
      <TextOf k="oauth_authorization_url" label="Page to sign in on" required max={300} help="Also called authorization URL." check={(v) => wrongAddress(v, "in the fields for it")} />
      <TokenAddress />
      <Rights />
      <FormFold label="More settings">
        <ListOf k="oauth_prompt" label="When someone signs in" options={PROMPTS} />
        {!mcp && <YesOf k="oauth_pkce" usual label="Protect the sign-in with PKCE" help="Turn it off only if the other system refuses it." />}
        <Style />
        {!mcp && <Lifetime />}
      </FormFold>
    </>
  );
}

const OF_GRANT = ["jwt_algorithm", "jwt_client_secret", "jwt_private_key_pem", "jwt_key_id", "jwt_issuer", "jwt_subject", "jwt_audience", "jwt_token_lifetime", "jwt_issued_at_skew", "oauth_username", "oauth_password", "oauth_scope_placement"];

/** The portal gets its access token by itself. */
export function MachineFields() {
  const { kind, config, replace } = useEditor();
  const grant = textOf(config, "oauth_grant") || "client_credentials";
  const change = (next: string) => {
    // Beside a signing key, the client secret cannot come from a stored secret.
    const rest = next === "jwt_bearer" && secretAt(config, "oauth_client_secret").startsWith("{{") ? withSecret(config, "oauth_client_secret", undefined) : config;
    replace(withValues(without(rest, OF_GRANT), { oauth_grant: next, ...(next === "jwt_bearer" ? { jwt_algorithm: "RS256" } : {}) }));
  };
  return (
    <>
      {kind !== "mcp" && (
        <RadioField
          label="The other system gives" value={grant} onChange={change}
          options={[
            { value: "client_credentials", label: "A client ID and a secret", help: "The usual way." },
            { value: "jwt_bearer", label: "A registered signing key", help: "The portal signs a short token and exchanges it." },
            { value: "password", label: "Only a user and a password", help: "An old way. Use it when there is no other." },
          ]}
        />
      )}
      <TokenAddress />
      {grant === "jwt_bearer" && <ClaimFields address="token address" />}
      {grant === "password" && <><TextOf k="oauth_username" label="User" required max={300} /><SecretOf k="oauth_password" label="Password" required /></>}
      <Client grant={grant} />
      <Rights />
      <FormFold label="More settings">
        {grant === "jwt_bearer" && <><MoreClaims /><ListOf k="oauth_scope_placement" label="The rights are written" options={[["", "In the text of the request (usual)"], ["claim", "In the signed token"], ["both", "In both"]]} /></>}
        <Style />
        {kind !== "mcp" && <Lifetime />}
      </FormFold>
    </>
  );
}

/** The client of the app. Only the usual way needs it. */
function Client({ grant }: { grant: string }) {
  const { config } = useEditor();
  const needed = grant === "client_credentials";
  const hasSecret = secretAt(config, "oauth_client_secret") !== "";
  return (
    <>
      <TextOf
        k="oauth_client_id" label="Client ID" max={300} required={needed || hasSecret} help={needed ? undefined : "Only if the other system asks for it."}
        missing={needed ? undefined : "Enter the client ID that belongs to the secret."}
      />
      <SecretOf key={grant} k="oauth_client_secret" label="Client secret" required={needed} typedOnly={grant === "jwt_bearer"} out={needed ? undefined : "Take the client secret out"} />
    </>
  );
}
