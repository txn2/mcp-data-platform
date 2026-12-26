import type { AppSecret } from "@/api/applications/secrets";
import type { SignedIn, SignInService } from "@/api/applications/signIn";
import type { Values } from "@/api/applications/variables";
import { ago, ME } from "./apps";

// The values, secrets and sign-in services of the mock applications.

export interface MockVariable {
  name: string;
  values: Values;
  readBy: { id: string; name: string }[];
  version: number;
  at: string;
}

const variable = (name: string, values: Values, readBy: MockVariable["readBy"] = [], minutes = 900): MockVariable => ({ name, values, readBy, version: 1, at: ago(minutes) });
const INTAKE = { id: "script-002", name: "Order intake API" };
const REPORT = { id: "script-001", name: "Daily sales report" };

const variables = (): Record<string, MockVariable[]> => ({
  shop: [
    variable("SUPPLIER_CONNECTION", { "": "supplier-api-test", prod: "supplier-api" }, [INTAKE]),
    variable("SUPPLIER_KEY", { "": "{{secret:supplier-api-key-test}}", prod: "Bearer {{secret:supplier-api-key}}" }, [INTAKE]),
    variable("ORDER_LIMIT", { "": "500" }, [INTAKE, REPORT]),
    variable("REPORT_EMAIL", { prod: "purchasing@example.com" }, [REPORT]),
    variable("OPENING_TEXT", { "": "Orders that arrive before 14:00 are sent on the same day.\nOrders on Sunday are sent on Monday." }),
  ],
  "stock-count": [
    variable("SCANNER_KEY", { "": "{{secret:scanner-key}}" }, [{ id: "stock-save", name: "Save a count" }]),
    ...Array.from({ length: 12 }, (_, i) => variable(`STORE_GROUP_${i + 1}`, { "": String(100 + i * 7) })),
  ],
});

/** Secrets that were deleted while something still names them. */
export const GONE = ["scanner-key"];

const MINE = ["lee.park@example.com", "david.park@example.com", ME];
const secret = (app: string, name: string, person: string, minutes: number): AppSecret => ({ name: `app/${app}/${name}`, secret: name, person, kind: "value", set_by: person || ME, set_at: ago(minutes) });
const secrets = (): Record<string, AppSecret[]> => ({
  shop: [secret("shop", "supplier-account", "", 9000), secret("shop", "supplier-password", MINE[0]!, 200), secret("shop", "supplier-login", MINE[1]!, 1500), secret("shop", "supplier-token", MINE[2]!, 2800)],
  "stock-count": Array.from({ length: 70 }, (_, i) => secret("stock-count", `scanner-pin-${i + 1}`, i % 9 ? `store${i}@example.com` : "", 100 * i + 5)),
});

const secretConnections = (): Record<string, string[]> => ({ shop: ["supplier-api"], "stock-count": ["supplier-api", "old-scanner"] });

const SERVICE: SignInService = {
  issuer: "https://login.example.com", client_id: "shop-dev", client_secret: "shop-dev-oidc", scopes: ["openid", "email", "profile"], claim_subject: "sub", claim_email: "email", claim_name: "name", claim_roles: "groups",
  require_verified_email: true, session_seconds: 28_800, idle_seconds: 3_600, signed_out_redirect: "/",
};
const services = (): Record<string, SignInService> => ({ "shop/dev": SERVICE, "stock-count/prod": { ...SERVICE, client_id: "stock-count" } });

const NAMES = ["Kim Park", "Ana Ruiz", "", "Lucia Conti", "Omar Haddad", "Nina Holm"];
const person = (i: number): SignedIn => ({
  id: `as_${i}`, name: i > 5 ? `${NAMES[i % 6] || "Tom Weber"} ${Math.floor(i / 6) + 1}` : NAMES[i]!, email: i === 2 ? "" : `person${i + 1}@supplier.example.com`, subject: `8f2c61${i + 10}`, created_at: ago(20 + ((i * 7) % 400)), last_seen_at: ago((i * 3) % 55),
  ends_at: new Date(Date.now() + 3_600_000).toISOString(),
});
const signedIn = (): Record<string, SignedIn[]> => ({ "shop/dev": [person(0), person(1), person(2)], "stock-count/prod": Array.from({ length: 64 }, (_, i) => person(i)) });

const all = () => ({ variables: variables(), secrets: secrets(), secretConnections: secretConnections(), services: services(), signedIn: signedIn(), waiting: {} as Record<string, { id: string; by: string; at: string }> });
export let appData = all();
export const resetAppData = () => { appData = all(); };
