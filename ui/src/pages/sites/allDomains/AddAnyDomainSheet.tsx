import { useState } from "react";

import { toastWithUndo, undoChange } from "@/api/changes";
import { findApplications } from "@/api/applications/list";
import { useAddDomain, useDomainsRefresh, type DomainChanged } from "@/api/sites/domains";
import { useSite, type Site } from "@/api/sites/site";
import { findSites } from "@/api/sites/siteList";
import { ListField, RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import type { PickSource } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { HostField, hostOf, OpenField, RoleField, roleBody, useTypedDomain, type Open, type Role } from "../domains/AddDomainFields";
import { FormSheet } from "../FormSheet";

const ONLY_DEV = "It has only dev, where people change the website.";

const SITES: PickSource = {
  word: ["site", "sites"],
  placeholder: "Search sites",
  search: async (q, signal) => {
    const found = await findSites(q, signal);
    return { total: found.total, items: found.items.map((s) => ({ id: s.name, name: s.name, detail: s.owner_email, reason: s.environments.length < 2 ? ONLY_DEV : undefined })) };
  },
};
const APPLICATIONS: PickSource = {
  word: ["application", "applications"],
  placeholder: "Search applications",
  search: async (q) => {
    const found = await findApplications(q);
    return { total: found.total, items: found.items.map((a) => ({ id: a.name, name: a.name, detail: a.owner_email })) };
  },
};

interface Placed { environment: string; role: Role; open: Open }

/** What is chosen for a site: the environment, and its place among the domains there. */
function placeIn(site: Site | undefined, { environment, role, open }: Placed) {
  const later = (site?.environments ?? []).slice(1).map((e) => e.name);
  const env = later.includes(environment) ? environment : (later[later.length - 1] ?? "");
  const there = (site?.domains ?? []).filter((d) => d.environment === env);
  const main = there.find((d) => d.primary);
  const redirects = Boolean(main) && role === "redirect";
  return { later, env, main, redirects, lead: there.filter((d) => d.mode === "redirect"), body: { environment: env, ...roleBody(role, Boolean(main)), public: !redirects && open === "anyone" } };
}

/** What a site opens there, once the site is read. */
function SiteFields({ read, placed, onPlaced }: { read: ReturnType<typeof useSite>; placed: Placed; onPlaced: (placed: Placed) => void }) {
  if (!read.data) return read.isError ? <NotLoaded small what="The site" onRetry={() => void read.refetch()} /> : <Loading label="Loading the site"><LoadingRows rows={2} /></Loading>;
  const place = placeIn(read.data, placed);
  const change = (part: Partial<Placed>) => onPlaced({ ...placed, ...part });
  return (
    <>
      <ListField label="Environment to open" required help="dev cannot have a domain, because people change the website there." value={place.env} onChange={(environment) => change({ environment })} options={place.later.map((e) => ({ value: e, label: e }))} />
      {place.main && <RoleField main={place.main} lead={place.lead.map((d) => d.hostname)} value={placed.role} onChange={(role) => change({ role })} />}
      {!place.redirects && <OpenField environment={place.env} value={placed.open} onChange={(open) => change({ open })} asks={false} />}
    </>
  );
}

const known = (name: string | null) => (name ? [{ id: name, name }] : []);

/** Adds a domain for any site or application (#3453). */
export function AddAnyDomainSheet({ onClose, onAdded }: { onClose: () => void; onAdded: (host: string) => void }) {
  const [typed, setTyped] = useState("");
  const [opens, setOpens] = useState<"site" | "application">("site");
  const [site, setSite] = useState<string | null>(null);
  const [application, setApplication] = useState<string | null>(null);
  const [placed, setPlaced] = useState<Placed>({ environment: "", role: "redirect", open: "sign_in" });
  const read = useSite(site ?? "", site !== null);
  const check = useTypedDomain(typed);
  const add = useAddDomain();
  const refresh = useDomainsRefresh(site ?? undefined);
  const added = ({ hostname, undo }: DomainChanged) => {
    const said = `${hostname} is added. Create its DNS record next.`;
    if (undo) toastWithUndo(said, () => undoChange(undo), refresh);
    else toast({ text: said });
    refresh();
    onAdded(hostname);
  };
  const forSite = opens === "site";
  const send = () => {
    // The environments of the site are not read yet: there is nothing to send.
    if (forSite && !read.data) return;
    add.mutate({ hostname: hostOf(typed, check), ...(forSite ? { site: site!, ...placeIn(read.data, placed).body } : { application: application! }) }, { onSuccess: added });
  };
  return (
    <FormSheet title="Add a domain" act="Add domain" acting="Adding…" fault="The domain was not added" dirty={Boolean(typed || site || application)} busy={add.isPending} error={add.error} onSubmit={send} onClose={onClose}>
      <HostField value={typed} onChange={setTyped} check={check} />
      <RadioField label="Opens" required value={opens} onChange={setOpens} options={[{ value: "site", label: "A site", help: "Its website opens at this domain." }, { value: "application", label: "An application", help: "Its pages and endpoints answer at this domain. Each endpoint decides who can open it." }]} />
      {forSite
        ? <PickOneField label="Site" required missing="Choose a site." source={SITES} value={site} known={known(site)} onChange={setSite} />
        : <PickOneField label="Application" required missing="Choose an application." source={APPLICATIONS} value={application} known={known(application)} onChange={setApplication} />}
      {forSite && site && <SiteFields read={read} placed={placed} onPlaced={setPlaced} />}
    </FormSheet>
  );
}
