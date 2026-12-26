import { useState } from "react";

import { targetOf, useChangeAccess, type AccessEntry, type SiteLevel } from "@/api/sites/access";
import { useSiteDone } from "@/api/sites/base";
import type { Site } from "@/api/sites/site";
import { useNameOf } from "../frame/SiteHead";
import { FormSheet } from "../FormSheet";
import { EnvironmentChoice, Levels } from "../share/Levels";
import { asSentence } from "../words";
import { entryName, lowered, sayCan } from "./accessWords";
import { usePersonaName } from "./usePersonaName";

/** Why this one cannot manage the site, or nothing. */
function cannotManage(e: AccessEntry): string | undefined {
  if (e.kind === "persona") return "A persona cannot manage a site. Share with a person or a team instead.";
  return e.external ? "People outside the organization cannot manage a site." : undefined;
}

export function ChangeAccessSheet({ site, entry: e, onClose }: { site: Site; entry: AccessEntry; onClose: () => void }) {
  const [level, setLevel] = useState<SiteLevel>(e.level);
  const [environments, setEnvironments] = useState(e.level === "manage" ? site.environments.map((x) => x.name) : e.environments);
  const change = useChangeAccess(site.name);
  const done = useSiteDone(site.name);
  const name = entryName(e, useNameOf(e.email), usePersonaName());
  const kept = site.environments.map((x) => x.name).filter((x) => environments.includes(x));
  const same = level === e.level && (level === "manage" || kept.join() === e.environments.join());
  const send = () => change.mutate({ ...targetOf(e), level, environments: level === "manage" ? [] : kept }, {
    onSuccess: ({ undo }) => {
      onClose();
      done(`${asSentence(name)} now ${lowered(sayCan({ level, environments: kept }))}`, undo);
    },
  });
  return (
    <FormSheet title={`Access for ${name}`} act="Save" acting="Saving…" fault="The access could not be changed" dirty={!same} busy={change.isPending} error={change.error} onSubmit={same ? onClose : send} onClose={onClose}>
      {e.kind === "organization"
        ? <EnvironmentChoice site={site} value={environments} onChange={setEnvironments} />
        : <Levels site={site} team={e.kind === "team"} level={level} onLevel={setLevel} environments={environments} onEnvironments={setEnvironments} barred={cannotManage(e)} />}
      {(e.kind === "organization" || level === "view") && environments.length === 0 && <p className="text-muted-foreground">To remove all access, close this window and choose “Remove access”.</p>}
    </FormSheet>
  );
}
