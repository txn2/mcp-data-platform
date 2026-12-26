import { RadioField } from "@/components/ui/choice-field";
import { CopyLine } from "@/components/ui/code";
import { FormFold } from "@/components/ui/form-fold";
import { secretAt, textOf, withSecret, without, withValues } from "../config";
import { useEditor } from "../context";
import { LengthOf, ListOf, TextOf, YesOf } from "../fields";
import { SecretOf } from "../SecretOf";
import { tidyRights, wrongAddress } from "./checks";
import { ClaimFields, MoreClaims } from "./JwtFields";

function Rights({ help = "Separate scopes with spaces." }: { help?: string }) {
  const { set } = useEditor();
  return <TextOf k="oauth_scope" label="Scopes" max={1000} help={help} onLeave={(v) => set({ oauth_scope: tidyRights(v) })} />;
}
const TokenAddress = () => <TextOf k="oauth_token_url" label="Token URL" required max={300} help="The URL where the portal requests access tokens." check={(v) => wrongAddress(v, "in the username and password fields")} />;
const Style = () => <ListOf k="oauth_endpoint_auth_style" label="Client authentication" help="Change this only if the other system requires it." options={[["", "Header (default)"], ["params", "Request body"]]} />;
const Lifetime = () => <LengthOf k="oauth_token_lifetime" label="Access token lifetime" units={["s", "m", "h"]} min={1} max={86_400 * 365} example="15 minutes" help="Used only if the other system does not return a lifetime. Default: 15 minutes." />;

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
      label="Client registration" value={config.oauth_registration === "automatic" ? "auto" : "own"} onChange={choose}
      options={[
        { value: "auto", label: "Automatic", help: "The portal registers itself at the server when you save." },
        { value: "own", label: "Manual", help: "Use the client ID and secret of an app that you registered." },
      ]}
    />
  );
}

const PROMPTS = [["", "Default of the other system"], ["login", "Always ask for the password"], ["consent", "Always ask for consent"], ["select_account", "Always ask for the account"], ["none", "Never ask (fails if input is needed)"]] as const;

/** Someone signs in once on the page of the other system. */
export function PersonFields() {
  const { kind, config, redirectUrl } = useEditor();
  const mcp = kind === "mcp";
  if (mcp && config.oauth_registration === "automatic") return <><WhoRegisters /><Rights help="Separate scopes with spaces. Leave empty to use the scopes that the server suggests." /></>;
  return (
    <>
      {mcp && <WhoRegisters />}
      <CopyLine title="Redirect URL" help="Enter this exact URL when you register the app in the other system. It is also called callback URL." text={redirectUrl} />
      <TextOf k="oauth_client_id" label="Client ID" required={mcp} max={300} help={mcp ? undefined : "You can save without it and enter it after the app is registered."} />
      <SecretOf k="oauth_client_secret" label="Client secret" required={mcp} />
      <TextOf k="oauth_authorization_url" label="Authorization URL" required max={300} help="The page where people sign in." check={(v) => wrongAddress(v, "in the username and password fields")} />
      <TokenAddress />
      <Rights />
      <FormFold label="More settings">
        <ListOf k="oauth_prompt" label="Sign-in prompt" options={PROMPTS} />
        {!mcp && <YesOf k="oauth_pkce" usual label="Use PKCE" help="Turn this off only if the other system does not support it." />}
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
          label="Grant type" value={grant} onChange={change}
          options={[
            { value: "client_credentials", label: "Client ID and secret (client credentials)", help: "Recommended." },
            { value: "jwt_bearer", label: "Signed token (JWT bearer)", help: "The portal signs a short-lived token and exchanges it for an access token." },
            { value: "password", label: "Username and password", help: "Outdated. Use this only if the other system supports nothing else." },
          ]}
        />
      )}
      <TokenAddress />
      {grant === "jwt_bearer" && <ClaimFields address="token URL" />}
      {grant === "password" && <><TextOf k="oauth_username" label="Username" required max={300} /><SecretOf k="oauth_password" label="Password" required /></>}
      <Client grant={grant} />
      <Rights />
      <FormFold label="More settings">
        {grant === "jwt_bearer" && <><MoreClaims /><ListOf k="oauth_scope_placement" label="Scope location" options={[["", "Request body (default)"], ["claim", "Signed token"], ["both", "Both"]]} /></>}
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
        k="oauth_client_id" label="Client ID" max={300} required={needed || hasSecret} help={needed ? undefined : "Required only if the other system asks for it."}
        missing={needed ? undefined : "Enter the client ID for this secret."}
      />
      <SecretOf key={grant} k="oauth_client_secret" label="Client secret" required={needed} typedOnly={grant === "jwt_bearer"} out={needed ? undefined : "Remove client secret"} />
    </>
  );
}
