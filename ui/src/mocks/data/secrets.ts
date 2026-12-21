import type { EffectiveConnection, Secret } from "@/api/admin/types";

// Stored secrets for the demo portal (#2051). No value: the server never
// returns one.
export const mockSecrets: Secret[] = [
  {
    name: "portal_password",
    description:
      "Sign-in for the ACME supplier portal, typed by the weekly invoice download automation.",
    kind: "value",
    waiting: false,
    allow_connections: ["selenium-grid"],
    allow_personas: [],
    created_by: "admin@example.com",
    updated_by: "admin@example.com",
    created_at: "2026-09-30T14:02:00Z",
    updated_at: "2026-10-06T09:15:00Z",
  },
  {
    name: "billing_api_key",
    description:
      "Key the billing API wants in the request body of its export call.",
    kind: "value",
    waiting: false,
    allow_connections: ["billing-api"],
    allow_personas: ["admin", "finance"],
    created_by: "admin@example.com",
    updated_by: "ops@example.com",
    created_at: "2026-09-12T10:40:00Z",
    updated_at: "2026-09-12T10:40:00Z",
  },
  {
    // An authenticator seed (#2065): the supplier portal's second factor,
    // whose code the same automation types after the password.
    name: "portal_mfa",
    description: "Authenticator for the ACME supplier portal's second sign-in step.",
    kind: "totp",
    waiting: false,
    totp: { algorithm: "SHA1", digits: 6, period: 30 },
    allow_connections: ["selenium-grid"],
    allow_personas: [],
    created_by: "admin@example.com",
    updated_by: "admin@example.com",
    created_at: "2026-10-07T16:20:00Z",
    updated_at: "2026-10-07T16:20:00Z",
  },
  {
    // A long description and many connections, the row the table must wrap
    // rather than draw over its neighbours (#2070).
    name: "reporting_service_account",
    description:
      "Service account reports-reader@acme-reporting.iam.gserviceaccount.com, key id 3f9a1c0be27d4a6f, backing the sheets, drive, drive exports and bigquery connections.",
    kind: "value",
    waiting: false,
    allow_connections: ["google-sheets", "google-drive", "google-drive-exports", "bigquery-export", "search-console"],
    allow_personas: ["admin", "reporting-analyst"],
    created_by: "admin@example.com",
    updated_by: "ops@example.com",
    created_at: "2026-10-08T11:05:00Z",
    updated_at: "2026-10-09T08:30:00Z",
  },
];

// A secret an agent created before anybody had its value (#3199). It is kept
// out of mockSecrets, whose rows other fixtures link to projects.
export const mockWaitingSecret: Secret = {
  name: "acme-shipping-key",
  description: "API key of the shipping account",
  kind: "value",
  waiting: true,
  allow_connections: ["acme-shipping", "acme-shipping-test"],
  allow_personas: [],
  created_by: "dana.ruiz@example.com",
  created_by_agent: true,
  updated_by: "dana.ruiz@example.com",
  created_at: "2026-12-20T15:20:00Z",
  updated_at: "2026-12-20T15:20:00Z",
};

/** mockShippingConnections are the two connections allowed that secret: one
 * that sends it, and waits while it has no value, and one that does not. */
export function mockShippingConnections(waiting: string[]): EffectiveConnection[] {
  const shared = { kind: "api", source: "database" as const, tools: [], created_by: "dana.ruiz@example.com", updated_at: "2026-12-20T15:24:00Z" };
  return [
    {
      ...shared,
      name: "acme-shipping",
      connection: "acme-shipping",
      description: "Rates, labels and tracking for outbound orders.",
      config: {
        base_url: "https://api.shipping.example.com",
        auth_mode: "api_key",
        credential: "{{secret:acme-shipping-key}}",
        catalog_id: "acme-shipping",
      },
      waiting_for: waiting.filter((name) => name === mockWaitingSecret.name),
    },
    {
      ...shared,
      name: "acme-shipping-test",
      connection: "acme-shipping-test",
      description: "The shipping account's sandbox.",
      config: { base_url: "https://sandbox.shipping.example.com", auth_mode: "none", catalog_id: "acme-shipping" },
      waiting_for: [],
    },
  ];
}
