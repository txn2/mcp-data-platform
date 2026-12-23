// People (#2269, #2882, #2883): the personas a person holds and where they
// come from, No access, and the addresses that sign in as them.

export type PersonSource = "assigned" | "identity_provider" | "no_access";
export type CombineMode = "priority" | "all";
export type PeopleFilter =
  | "all"
  | "assigned"
  | "identity_provider"
  | "not_signed_in"
  | "no_access";

export interface PersonaRef {
  name: string;
  display_name: string;
  external?: boolean;
}

export interface NoAccessMark {
  by: string;
  at?: string;
}

export interface PersonRow {
  email: string;
  primary_email: string;
  first_name: string;
  last_name: string;
  aliases: string[];
  /** The personas held now, from every source. */
  personas: PersonaRef[];
  /** Assigned in the platform; one not in personas does not apply. */
  assigned_personas: PersonaRef[];
  identity_provider_personas: PersonaRef[];
  /** What the last sign-in said of the address; absent until one records it. */
  email_verified?: boolean;
  source: PersonSource;
  identity_provider_roles: string[];
  signed_in: boolean;
  last_seen_at?: string;
  no_access?: NoAccessMark;
}

export interface PeopleCounts {
  all: number;
  assigned: number;
  identity_provider: number;
  not_signed_in: number;
  no_access: number;
}

export interface PeopleList {
  people: PersonRow[];
  total: number;
  counts: PeopleCounts;
  combine: CombineMode;
}

export interface RoleGrant {
  role: string;
  persona?: string;
  /** Set for a role assigned in the platform (#2902). */
  assigned?: boolean;
}

/** PersonPersona is a persona an administrator assigned to a person. */
export interface PersonPersona {
  persona: string;
  assigned_by: string;
  assigned_at?: string;
}

export interface PersonAddress {
  address: string;
  added_by?: string;
  added_at?: string;
  signed_in_at?: string;
}

export interface PersonDetail extends PersonRow {
  addresses: PersonAddress[];
  notify_to: string;
  role_grants: RoleGrant[];
  persona_assignments: PersonPersona[];
  /** Roles assigned in the platform (#2902), presented on every request. */
  assigned_roles: AssignedRole[];
}

/** AssignedRole is a role an administrator assigned to a person (#2902). */
export interface AssignedRole {
  role: string;
  assigned_by: string;
  assigned_at?: string;
}

/** RoleCheck is what assigning a role would change, changing nothing (#2902). */
export interface RoleCheck {
  role: string;
  /** Personas the role would add. */
  personas: PersonaRef[];
  personas_assigned: boolean;
  /** The address was not verified at the last sign-in, so the role would not apply yet. */
  unverified_address: boolean;
  /** Personas whose folder and prompts the role opens, whatever persona the person holds. */
  persona_folders: PersonaRef[];
  /** Automations granted to the role, by name. */
  automations: string[];
  refused?: { code: string; detail: string };
}

export interface AddPersonInput {
  email: string;
  first_name: string;
  last_name: string;
  personas: string[];
}

/** AddressSeen is what the platform found for an address it refused. */
export interface AddressSeen {
  person: boolean;
  last_seen_at?: string;
  signed_in: boolean;
  alias: boolean;
  primary: boolean;
  bound_keys: number;
  shares: number;
}

/** AliasMoves is what follows a person when an address becomes theirs (#2894). */
export interface AliasMoves {
  shares: number;
  view_shares: number;
  site_grants: number;
  addresses: number;
  directory_entry: boolean;
}

/** AliasFound is what the platform found for an address refused as an alias. */
export interface AliasFound {
  signed_in: boolean;
  last_seen_at?: string;
  held_by?: string;
  moves: AliasMoves;
}

/** AddressCheck is what adding an address would do, changing nothing. */
export interface AddressCheck {
  address: string;
  moves: AliasMoves;
  refused?: { code: string; detail: string; alias?: AliasFound };
}

export interface NotGranted {
  persona: string;
  why: "denies" | "not_allowed";
  rule?: string;
}

export interface AccessRow {
  name: string;
  granted_by: string[];
  rule?: string;
  not_granted: NotGranted[];
}

export interface PortalAccessRow {
  area: string;
  level: string;
  granted_by: string[];
}

export interface AccessSplit {
  tool: string;
  connection: string;
  tool_from: string;
  connection_from: string;
}

export interface AccessReport {
  email: string;
  personas: PersonaRef[];
  combined: boolean;
  tools: AccessRow[];
  connections: AccessRow[];
  portal: PortalAccessRow[];
  split?: AccessSplit;
}

export interface HeldWithAs {
  email: string;
  also: string[];
}

export interface PersonaPeople {
  persona: string;
  assigned: string[];
  roles: string[];
  signed_in_with: number;
  held_with: HeldWithAs[];
}

export interface PersonasSettings {
  combine: CombineMode;
  updated_by?: string;
  updated_at?: string;
}

export interface CombineChange {
  email: string;
  name: string;
  personas: string[];
  gains_connections: string[];
  loses_connections: string[];
  gains_tools: number;
  loses_tools: number;
}

export interface CombinePreview {
  combine: CombineMode;
  changes: CombineChange[];
}

/** Account is the caller's own: GET /api/v1/portal/me/account. */
export interface Account {
  email: string;
  primary_email: string;
  personas: PersonaRef[];
  source: "assigned" | "identity_provider";
  addresses: PersonAddress[];
  notify_to: string;
}
