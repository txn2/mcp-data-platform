import { useState } from "react";
import type { SiteGrant, TeamGrant } from "@/api/portal/hooks/sites";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { errorText, listed } from "./siteFormat";

// What the Access tab asks before it takes someone's access away (#3550): one
// question naming who, the site and what they lose.

export interface Removal {
  title: string;
  description: string;
  /** What is said when the server refuses it. */
  failure: string;
  run: () => Promise<unknown>;
}

export function RemovalDialog({ removal, onClose }: { removal: Removal; onClose: () => void }) {
  const [failure, setFailure] = useState<string | null>(null);
  const confirm = async () => {
    setFailure(null);
    try {
      await removal.run();
    } catch (e) {
      setFailure(errorText(e, removal.failure));
      return;
    }
    onClose();
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      destructive
      title={removal.title}
      description={removal.description}
      confirmLabel="Remove"
      error={failure}
      onConfirm={confirm}
    />
  );
}

type Words = Pick<Removal, "title" | "description">;

const opened = (envs: string[]) => (envs.length > 0 ? listed(envs) : "any private environment");

/** grantWords is the question for one share or one person who manages.
 * otherWays is whether a persona, a team or everyone internal is listed too,
 * through which a person could still get in. */
export function grantWords(g: SiteGrant, site: string, otherWays: boolean): Words {
  if (g.persona) {
    return {
      title: `Remove the ${g.persona} persona from ${site}?`,
      description: `Everyone who reaches ${opened(g.environments)} only through this persona can no longer open it.`,
    };
  }
  const unless = otherWays ? " A persona or team they belong to can still let them in." : "";
  if (g.level === "manage") {
    return { title: `Remove ${g.email} from ${site}?`, description: `They can no longer manage the site or open its private environments.${unless}` };
  }
  return { title: `Remove ${g.email} from ${site}?`, description: `They can no longer open ${opened(g.environments)}.${unless}` };
}

/** teamWords is the question for a project team. */
export function teamWords(g: TeamGrant, site: string): Words {
  const people = `${g.people_count} ${g.people_count === 1 ? "person" : "people"}`;
  const personas = g.persona_count > 0 ? ` and ${g.persona_count} ${g.persona_count === 1 ? "persona" : "personas"}` : "";
  return {
    title: g.project_name ? `Remove the ${g.project_name} team from ${site}?` : `Remove this project's team from ${site}?`,
    description: `It reaches ${people}${personas} today. Those with no other access can no longer open the site.`,
  };
}

/** internalWords is the question for everyone internal. */
export function internalWords(envs: string[]): Words {
  const names = listed(envs);
  return { title: `Stop sharing ${names} with everyone internal?`, description: `Only the people, personas and teams listed can open ${names}.` };
}
