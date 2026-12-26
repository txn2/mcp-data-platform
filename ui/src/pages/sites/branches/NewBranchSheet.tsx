import { useState } from "react";

import { useBranchPlan, useStartBranch } from "@/api/sites/branches";
import { DEV, environmentOf, PROD, type Site } from "@/api/sites/site";
import { RadioField } from "@/components/ui/choice-field";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import { useSiteDone } from "@/api/sites/base";
import { listed } from "@/lib/peopleWords";
import { sayCount } from "@/lib/values";
import { ApiError } from "@/api/portal/client";
import { FormSheet } from "../FormSheet";
import type { DialogProps } from "../frame/dialogs";
import { PersonName } from "../frame/SiteHead";
import { CheckedField } from "../CheckedField";
import { useCheckedName } from "../list/NewSiteSheet";
import { bareAddress, DESCRIPTION_MAX, NAME_MAX, quoted, toSite } from "../words";

type From = "prod" | "dev" | "empty";

/** What the name of a branch starts with: the name of its site, as far as there is room for more. */
const stemOf = (site: string) => site.slice(0, 36).replace(/-+$/, "");

function startsOf(site: Site) {
  const prod = environmentOf(site, PROD)?.release ?? 0;
  const dev = environmentOf(site, DEV)?.release ?? 0;
  const ahead = prod > 0 && dev === prod ? "The same release as prod." : `Release ${sayCount(dev)}, with changes that are not in prod yet.`;
  return [
    { value: "prod" as const, label: "prod", help: prod ? `Release ${sayCount(prod)}, which visitors see now.` : undefined, reason: prod ? undefined : "prod has no release yet." },
    { value: "dev" as const, label: "dev", help: ahead },
    { value: "empty" as const, label: "An empty site", help: "For starting again without the present files." },
  ];
}

const sayCalled = (name: string, address?: string) => `The branch is called ${name}${address ? ` and opens at ${bareAddress(address)}` : ""}.`;

/** What visitors see now, once there is something. */
const firstOf = (site: Site): From => (environmentOf(site, PROD)?.release ? "prod" : "dev");

/** What the server has against the name, said at its field. */
const refusalOf = (error: Error | null) => (error instanceof ApiError && error.status === 422 ? error.message : undefined);

/** A separate copy of the site, for a change that takes weeks (#3393). */
export function NewBranchSheet({ site, onClose, onNavigate }: DialogProps) {
  const first = firstOf(site);
  const [name, setName] = useState("");
  const [from, setFrom] = useState<From>(first);
  const [description, setDescription] = useState("");
  const stem = stemOf(site.name);
  const check = useCheckedName(name.trim() ? `${stem}-${name}` : "");
  const start = useStartBranch(site.name);
  const done = useSiteDone(site.name);
  const refused = refusalOf(start.error);
  const send = () => start.mutate({ name: check?.name ?? `${stem}-${name.trim()}`, description: description.trim(), from }, {
    onSuccess: (made) => {
      onClose();
      onNavigate(toSite(made.name));
      done(`${made.name} is created. ${from === "empty" ? "Add its first files here." : "Change its files here."}`);
    },
  });
  const again = (value: string) => {
    if (start.isError) start.reset();
    setName(value);
  };
  return (
    <FormSheet title="New branch" about={quoted(site.name)} act="Create branch" acting="Creating…" fault="The branch was not created" dirty={Boolean(name || description) || from !== first} busy={start.isPending} error={!refused && start.error} onSubmit={send} onClose={onClose}>
      <p>A branch is a separate copy of the site, for a change that takes weeks. For a small change, use dev. You own the branch, and only you and administrators can open it until you share it.</p>
      <CheckedField label="Name" required missing="Type a name, such as new-design." example="new-design" max={NAME_MAX - 1 - stem.length} value={name} onChange={again} error={refused} refusal={check?.refusal} />
      <div role="status" className="empty:hidden">
        {check && !check.refusal && <p className="wrap-anywhere text-muted-foreground">{sayCalled(check.name, check.addresses.dev)}</p>}
      </div>
      <RadioField label="Start from" value={from} onChange={setFrom} options={startsOf(site)} />
      <LeftOut site={site.name} from={from} owner={site.owner_email} />
      <TextAreaField label="Description" help="Say what the branch is for. It is shown in the list of branches." max={DESCRIPTION_MAX} value={description} onChange={setDescription} />
    </FormSheet>
  );
}

/** The folders the branch would be made without, said before it is made. */
function LeftOut({ site, from, owner }: { site: string; from: From; owner: string }) {
  const plan = useBranchPlan(site, from);
  if (from === "empty") return null;
  if (plan.isError) return <Note tone="warn" title="It could not be checked whether you can open all folders of this site."><Button type="button" variant="link" className="px-0" onClick={() => void plan.refetch()}>Try again</Button></Note>;
  const left = plan.data?.left_out ?? [];
  if (left.length === 0) return null;
  const one = left.length === 1;
  const helper = left[0]!.added_by || owner;
  return (
    <Note tone="warn" title="Some pictures and pages will be missing in the branch.">
      <p>You cannot open {one ? "the folder that is" : "the folders that are"} shown at <span className="wrap-anywhere">{listed(left.map((f) => f.prefix))}</span>. <PersonName email={helper} /> can share {one ? "it" : "them"} with you.</p>
    </Note>
  );
}
