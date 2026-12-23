// How an mcp connection's sign-in client comes to be (#3249): the platform
// registers itself when the connection is saved, or an administrator enters a
// client they registered by hand.

type Config = Record<string, unknown>;

const REGISTRATION_KEY = "oauth_registration";

/** The keys a client and its addresses are kept under; none means anything under the other choice. */
const CLIENT_KEYS = [
  "oauth_registration_details",
  "oauth_registration_access_token",
  "oauth_authorization_url",
  "oauth_token_url",
  "oauth_client_id",
  "oauth_client_secret",
  "oauth_endpoint_auth_style",
  "oauth_prompt",
];

export function registersAutomatically(config: Config): boolean {
  return config[REGISTRATION_KEY] === "automatic";
}

/** withRegistration is config with the platform registering itself: no address or client of its own. */
export function withRegistration(config: Config): Config {
  return { ...without(config, CLIENT_KEYS), [REGISTRATION_KEY]: "automatic" };
}

/** withoutRegistration is config for a client entered by hand, starting from `typed`. */
export function withoutRegistration(config: Config, typed: Config = {}): Config {
  return { ...without(config, [REGISTRATION_KEY, ...CLIENT_KEYS]), ...typed };
}

/** clientKeysOf is what of config the other choice would drop, to put back if it is chosen again. */
export function clientKeysOf(config: Config): Config {
  return Object.fromEntries(
    CLIENT_KEYS.filter((k) => k in config).map((k) => [k, config[k]]),
  );
}

/**
 * withOAuth is config for an mcp connection that signs in with OAuth. One that
 * says nothing about how yet gets a browser sign-in and automatic registration.
 */
export function withOAuth(config: Config): Config {
  const next = { ...config, auth_mode: "oauth" };
  if (config.oauth_grant || config.oauth_client_id || config.oauth_token_url) {
    return next;
  }
  return withRegistration({ ...next, oauth_grant: "authorization_code" });
}

/**
 * withGrant is config with the grant chosen. Only a browser sign-in can use a
 * client the platform registers, and it does so unless a client is entered.
 */
export function withGrant(config: Config, grant: string): Config {
  const next = { ...config, oauth_grant: grant };
  if (grant !== "authorization_code") {
    return registersAutomatically(config) ? withoutRegistration(next) : next;
  }
  return config.oauth_client_id || config.oauth_token_url
    ? next
    : withRegistration(next);
}

function without(config: Config, keys: string[]): Config {
  return Object.fromEntries(
    Object.entries(config).filter(([k]) => !keys.includes(k)),
  );
}

/** Why a server could not be registered with, from the refusal's problem type. */
export type RegistrationRefusal =
  | "registration-not-offered"
  | "registration-not-trusted"
  | "registration-failed";

const TITLES: Record<RegistrationRefusal, string> = {
  "registration-not-offered": "This server does not register clients by itself",
  "registration-not-trusted": "The server's sign-in details can't be trusted",
  "registration-failed": "The platform could not register with this server",
};

/** registrationRefusal reads body's problem type, null when it is not one of these. */
export function registrationRefusal(body: unknown): RegistrationRefusal | null {
  const type = (body as { type?: unknown } | null | undefined)?.type;
  const code = typeof type === "string" ? type.split(":").pop() : "";
  return code && code in TITLES ? (code as RegistrationRefusal) : null;
}

export function refusalTitle(refusal: RegistrationRefusal): string {
  return TITLES[refusal];
}
