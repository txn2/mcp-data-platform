import { useState } from "react";

import { useSiteDone } from "@/api/sites/base";
import { useAddDomain, type OwnDomain } from "@/api/sites/domains";
import { environmentOf, type Site } from "@/api/sites/site";
import { ListField } from "@/components/ui/choice-field";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { useName } from "@/api/portal/hooks/names";
import { useAuthStore } from "@/stores/auth";
import { FormSheet } from "../FormSheet";
import { nameProblem, placesFor, slugOf } from "../environments/names";
import { HostField, hostOf, OpenField, RoleField, roleBody, useTypedDomain, type Open, type Role } from "./AddDomainFields";

/** Stands for an environment that is made with the domain. */
const NEW = "+";
const REASON_MAX = 1000;

interface Where { chosen: string; fresh: string; after: string }
const isNew = (w: Where) => w.chosen === NEW;

/** Which environment it opens: one of the site, or a new one after another. */
function WhereFields({ site, value, onChange }: { site: Site; value: Where; onChange: (where: Where) => void }) {
  const later = site.environments.slice(1).map((e) => e.name);
  const places = placesFor(site);
  const set = (part: Partial<Where>) => onChange({ ...value, ...part });
  return (
    <>
      <ListField label="Environment to open" required help="dev cannot have a domain, because people change the website there." value={value.chosen} onChange={(chosen) => set({ chosen })} options={[...later.map((e) => ({ value: e, label: e })), { value: NEW, label: "A new environment…" }]} />
      {isNew(value) && <TextField label="Name of the new environment" required max={Math.min(32, site.environment_name_room ?? 32)} example="test" missing="Type a name." help="Small letters, numbers and dashes. It opens nothing until you promote a release to it." value={value.fresh} onChange={(fresh) => set({ fresh })} check={(v) => nameProblem(site, slugOf(v))} />}
      {isNew(value) && places.length > 1 && <ListField label="Position" required value={value.after} onChange={(after) => set({ after })} options={places.map((n) => ({ value: n, label: `After ${n}` }))} />}
    </>
  );
}

/** Adds a domain to a site. The list then shows which record to create. */
export function AddDomainSheet({ site, domains, onClose }: { site: Site; domains: OwnDomain[]; onClose: () => void }) {
  const [typed, setTyped] = useState("");
  const [where, setWhere] = useState<Where>({ chosen: lastOf(site.environments.slice(1).map((e) => e.name)) ?? NEW, fresh: "", after: lastOf(placesFor(site)) ?? "dev" });
  const [role, setRole] = useState<Role>("redirect");
  const [open, setOpen] = useState<Open>("sign_in");
  const [reason, setReason] = useState("");
  const gates = useGates(site);
  const check = useTypedDomain(typed, site.name);
  const add = useAddDomain(site.name);
  const done = useSiteDone(site.name);

  const environment = isNew(where) ? slugOf(where.fresh) : where.chosen;
  const there = domains.filter((d) => d.environment === environment);
  const main = there.find((d) => d.primary);
  const redirects = main !== undefined && role === "redirect";
  const isPublic = wantsPublic(redirects, open);
  const asks = isPublic && gates.gated(environment);
  const send = () => add.mutate(
    { hostname: hostOf(typed, check), environment, after: isNew(where) ? where.after : undefined, ...roleBody(role, main !== undefined), public: isPublic, reason: asks ? reason.trim() : undefined },
    { onSuccess: (d) => { onClose(); done(`${d.hostname} is added. Create its DNS record next.`, d.undo); } },
  );
  return (
    <FormSheet title="Add a domain" about={site.name} act="Add domain" acting="Adding…" fault="The domain was not added" dirty={(typed + where.fresh + reason) !== ""} busy={add.isPending} error={add.error} onSubmit={send} onClose={onClose}>
      <HostField value={typed} onChange={setTyped} check={check} />
      <WhereFields site={site} value={where} onChange={setWhere} />
      {main && <RoleField main={main} lead={there.filter((d) => d.mode === "redirect").map((d) => d.hostname)} value={role} onChange={setRole} />}
      {!redirects && <OpenField environment={environment || "the environment"} value={open} onChange={setOpen} asks={gates.gated(environment)} reason={gates.locked} />}
      {asks && <TextAreaField label="Reason" required missing="Write a reason for the person who approves." max={REASON_MAX} value={reason} onChange={setReason} />}
    </FormSheet>
  );
}

const wantsPublic = (redirects: boolean, open: Open) => !redirects && open === "anyone";
const lastOf = (names: string[]): string | undefined => names[names.length - 1];

/** Who has to agree before anyone can open a domain, and who may ask. */
function useGates(site: Site) {
  const admin = useAuthStore((s) => s.user?.is_admin ?? false);
  const owner = useName(site.owner_email) ?? site.owner_email;
  return {
    gated: (environment: string) => !admin && environmentOf(site, environment)?.requires_approval === true,
    locked: site.permissions.own ? undefined : `Only the owner, ${owner}, or an administrator can make a domain public.`,
  };
}
