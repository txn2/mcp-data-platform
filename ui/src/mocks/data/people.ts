import type { PersonDetail } from "@/api/admin/types";

// People fixture (#2269, #2882, #2883): one person per state the Users list
// shows. Personas are the fixture's (src/mocks/data/personas.ts).

const ref = (name: string, display_name: string) => ({ name, display_name });
const ADMIN = ref("admin", "Administrator");
const ENGINEER = ref("data-engineer", "Data Engineer");
const ANALYST = ref("inventory-analyst", "Inventory Analyst");
const FINANCE = ref("finance-executive", "Finance Executive");
const STORE = ref("store-manager", "Store Manager");

function person(p: Partial<PersonDetail> & Pick<PersonDetail, "email">): PersonDetail {
  return {
    primary_email: p.email,
    first_name: "",
    last_name: "",
    aliases: [],
    personas: [],
    source: "identity_provider",
    identity_provider_roles: [],
    signed_in: true,
    addresses: [],
    notify_to: "",
    assigned_roles: [],
    role_grants: [],
    identity_provider_personas: [],
    assigned_personas: [],
    persona_assignments: [],
    ...p,
  };
}

export const mockPeople: PersonDetail[] = [
  person({
    email: "sarah.chen@example.com",
    first_name: "Sarah",
    last_name: "Chen",
    aliases: ["s.chen@example.com"],
    personas: [ENGINEER, ANALYST],
    identity_provider_roles: ["dp_engineer", "dp_inventory"],
    identity_provider_personas: [ENGINEER, ANALYST],
    role_grants: [
      { role: "dp_engineer", persona: "data-engineer" },
      { role: "dp_inventory", persona: "inventory-analyst" },
    ],
    last_seen_at: "2025-01-28T16:42:00Z",
    addresses: [{ address: "s.chen@example.com", added_by: "lisa.chang@example.com", added_at: "2025-01-20T09:15:00Z", signed_in_at: "2025-01-22T08:00:00Z" }],
  }),
  person({
    email: "lisa.chang@example.com",
    first_name: "Lisa",
    last_name: "Chang",
    personas: [ADMIN],
    identity_provider_roles: ["admin"],
    identity_provider_personas: [ADMIN],
    role_grants: [{ role: "admin", persona: "admin" }],
    last_seen_at: "2025-01-28T14:05:00Z",
  }),
  person({
    email: "david.park@example.com",
    first_name: "David",
    last_name: "Park",
    personas: [ANALYST, STORE],
    source: "assigned",
    assigned_personas: [STORE],
    persona_assignments: [{ persona: "store-manager", assigned_by: "lisa.chang@example.com", assigned_at: "2025-01-22T09:00:00Z" }],
    email_verified: true,
    identity_provider_roles: ["dp_inventory"],
    identity_provider_personas: [ANALYST],
    assigned_roles: [{ role: "finance-reports", assigned_by: "lisa.chang@example.com", assigned_at: "2025-01-26T09:00:00Z" }],
    role_grants: [{ role: "dp_inventory", persona: "inventory-analyst" }],
    last_seen_at: "2025-01-27T10:00:00Z",
  }),
  person({
    email: "marcus.johnson@example.com",
    first_name: "Marcus",
    last_name: "Johnson",
    personas: [ANALYST, FINANCE],
    source: "assigned",
    assigned_personas: [ANALYST, FINANCE],
    persona_assignments: [
      { persona: "finance-executive", assigned_by: "lisa.chang@example.com", assigned_at: "2025-01-24T15:30:00Z" },
      { persona: "inventory-analyst", assigned_by: "lisa.chang@example.com", assigned_at: "2025-01-24T15:30:00Z" },
    ],
    signed_in: false,
  }),
  person({
    email: "emily.watson@example.com",
    first_name: "Emily",
    last_name: "Watson",
    source: "no_access",
    identity_provider_roles: ["dp_engineer"],
    identity_provider_personas: [ENGINEER],
    role_grants: [{ role: "dp_engineer", persona: "data-engineer" }],
    last_seen_at: "2025-01-23T12:00:00Z",
    no_access: { by: "lisa.chang@example.com", at: "2025-01-24T09:00:00Z" },
  }),
  person({
    email: "amanda.lee@example.com",
    first_name: "Amanda",
    last_name: "Lee",
    personas: [ENGINEER],
    source: "assigned",
    assigned_personas: [FINANCE, STORE],
    persona_assignments: [
      { persona: "finance-executive", assigned_by: "lisa.chang@example.com", assigned_at: "2025-01-26T11:00:00Z" },
      { persona: "store-manager", assigned_by: "lisa.chang@example.com", assigned_at: "2025-01-26T11:00:00Z" },
    ],
    email_verified: false,
    identity_provider_roles: ["dp_engineer"],
    identity_provider_personas: [ENGINEER],
    role_grants: [{ role: "dp_engineer", persona: "data-engineer" }],
    last_seen_at: "2025-01-27T09:30:00Z",
  }),
  person({
    email: "kevin.wilson@example.com",
    first_name: "Kevin",
    last_name: "Wilson",
    identity_provider_roles: ["contractor"],
    role_grants: [{ role: "contractor" }],
    last_seen_at: "2025-01-10T12:00:00Z",
  }),
];
