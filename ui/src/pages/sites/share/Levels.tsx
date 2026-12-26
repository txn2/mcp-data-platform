import { useName } from "@/api/portal/hooks/names";
import type { SiteLevel } from "@/api/sites/access";
import type { Site } from "@/api/sites/site";
import { ChecksField, RadioField } from "@/components/ui/choice-field";
import { bareAddress } from "../words";

/** View or manage, and which environments somebody views. */
export function Levels({ site, team, level, onLevel, environments, onEnvironments, barred }: { site: Site; team: boolean; level: SiteLevel; onLevel: (l: SiteLevel) => void; environments: string[]; onEnvironments: (e: string[]) => void; /** Why whoever it is can never manage the site. */ barred?: string }) {
  const owner = useName(site.owner_email) ?? site.owner_email;
  const manage = { value: "manage" as const, label: "Can manage", help: "Publishes, promotes, rolls back and shares the site, in all environments.", reason: site.permissions.own ? barred : `Only the owner, ${owner}, or an administrator can choose this.` };
  return (
    <>
      <RadioField label="Access" value={level} onChange={onLevel} options={[{ value: "view", label: "Can view", help: "Opens the environments that you select below." }, manage]} />
      {team && level === "manage" && <p className="text-muted-foreground">This applies to the Leads and Members of the project. Viewers of the project can only view the site.</p>}
      {level === "view" && <EnvironmentChoice site={site} value={environments} onChange={onEnvironments} />}
    </>
  );
}

/** Which environments somebody can open, each with its address. */
export function EnvironmentChoice({ site, value, onChange }: { site: Site; value: string[]; onChange: (names: string[]) => void }) {
  return (
    <ChecksField
      label="Environments"
      required
      value={value}
      onChange={onChange}
      options={site.environments.map((e) => ({ value: e.name, label: e.name, help: [bareAddress(site.pages_addresses[e.name] || site.addresses[e.name] || ""), e.public_domains.length > 0 && `Anyone can open ${e.public_domains[0]}. This address needs access.`, !e.release && "There is no release yet."].filter(Boolean).join(". ").replace(/\.\. /g, ". ") }))}
    />
  );
}
