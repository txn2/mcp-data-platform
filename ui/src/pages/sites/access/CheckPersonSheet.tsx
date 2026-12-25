import { useState } from "react";
import { useQuery, type UseQueryResult } from "@tanstack/react-query";

import { personAccess, type PersonAccess } from "@/api/sites/access";
import type { Site } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { useName } from "@/api/portal/hooks/names";
import { listed } from "@/lib/peopleWords";
import { usePeopleSource } from "@/lib/pickerPeople";
import { useNameOf } from "../frame/SiteHead";
import { Quiet } from "../parts";
import { asSentence } from "../words";
import { sayCan, sayStill, sayWhy } from "./accessWords";
import { usePersonaName } from "./usePersonaName";

/** What one person can do with the site, and every reason for it. */
export function CheckPersonSheet({ site, email, onClose, onShare }: { site: Site; email?: string; onClose: () => void; onShare: (person: { email: string; name: string }) => void }) {
  const [who, setWho] = useState(email ?? "");
  const name = useName(who) ?? who;
  const people = usePeopleSource();
  const read = useQuery(personAccess(site.name, who));
  const none = who !== "" && read.data?.level === "";
  return (
    <Sheet
      open
      kind="small"
      onClose={onClose}
      title="Check one person"
      about="See what a person can do with this site, and why."
      footer={<><Button type="button" variant={none ? "outline" : "default"} onClick={onClose}>Close</Button>{none && <Button type="button" onClick={() => onShare({ email: who, name })}>Share with this person…</Button>}</>}
    >
      <PickOneField label="Person" required source={people} value={who || null} known={who ? [{ id: who, name, email: who }] : []} onChange={(id) => setWho(id ?? "")} />
      {who && <Found site={site} read={read} />}
    </Sheet>
  );
}

function Found({ site, read }: { site: Site; read: UseQueryResult<PersonAccess> }) {
  if (read.data) return <Answer site={site} access={read.data} />;
  return read.isError ? <NotLoaded small what="The access of this person" onRetry={() => void read.refetch()} /> : <Loading label="Looking for the reasons"><LoadingRows rows={3} /></Loading>;
}

/** What the person can do, in one sentence. */
function sayAll(a: PersonAccess, hasPublic: boolean): string {
  if (a.level === "manage") return "can manage this site, and open all environments";
  if (a.level === "view") return `can ${sayStill({ level: "view", environments: a.environments })}`;
  return hasPublic ? "cannot sign in to this site" : "cannot open this site";
}

function Answer({ site, access: a }: { site: Site; access: PersonAccess }) {
  const said = asSentence(useNameOf(a.email));
  const personaName = usePersonaName();
  const open = site.environments.filter((e) => e.public_domains.length > 0).map((e) => e.name);
  const [has, it] = open.length === 1 ? ["has a public domain", "it"] : ["have public domains", "them"];
  return (
    <div role="status" className="grid gap-3">
      <p>
        <b className="font-semibold">{said} {sayAll(a, open.length > 0)}.</b>
        {open.length > 0 && a.level !== "manage" && ` ${asSentence(listed(open))} ${has}, so everyone can open ${it} there.`}
      </p>
      {a.reasons.length > 0 && (
        <section className="grid gap-1" aria-label="Why">
          <h3 className="font-semibold">Why</h3>
          <ul className="divide-y border-y">{a.reasons.map((r, i) => <li key={i} className="flex flex-wrap justify-between gap-x-4 py-2"><span className="wrap-anywhere">{sayWhy(r, personaName)}</span><Quiet>{sayCan(r)}</Quiet></li>)}</ul>
        </section>
      )}
    </div>
  );
}
