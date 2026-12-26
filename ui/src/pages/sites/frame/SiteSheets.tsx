import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "@/api/portal/client";
import type { ServerList } from "@/api/list";
import { useName } from "@/api/portal/hooks/names";
import { post, SITES, sitePath, useSiteDone } from "@/api/sites/base";
import { deleteSite, useChangeSite, type Site, type SiteFacts } from "@/api/sites/site";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { AddToProjectDialog } from "@/components/projects/AddToProjectDialog";
import { Button } from "@/components/ui/button";
import { CheckField, RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { usePeopleSource } from "@/lib/pickerPeople";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { AskSheet } from "@/pages/projects/frame/AskSheet";
import { useAuthStore } from "@/stores/auth";
import { FormSheet } from "../FormSheet";
import { CheckedField } from "../CheckedField";
import { NameResult, useCheckedName } from "../list/NewSiteSheet";
import { bareAddress, DESCRIPTION_MAX, toSite, wordsOf, quoted } from "../words";
import type { DialogProps } from "./dialogs";

// What is done with the whole site (#3380): its description and owner, a
// project, a copy of it, closing a branch and deleting it.

interface AboutNow {
  version: string;
  description: string;
  owner: string;
}
const aboutOf = (site: Site, facts?: SiteFacts): AboutNow => ({ version: facts?.version ?? "", description: site.description, owner: site.owner_email });

export function AboutSheet({ site, facts, onClose }: DialogProps) {
  const [description, setDescription] = useState(site.description);
  const [owner, setOwner] = useState<string | null>(site.owner_email);
  const [keep, setKeep] = useState(true);
  const me = useAuthStore((s) => s.user?.email);
  const before = useName(site.owner_email) ?? site.owner_email;
  const mine = me === site.owner_email;
  const people = usePeopleSource();
  const change = useChangeSite(site.name);
  const done = useSiteDone(site.name);
  const saved = useSavedFirst<AboutNow>({
    start: aboutOf(site, facts),
    read: async () => {
      const [now, more] = await Promise.all([apiFetch<Site>(sitePath(site.name)), apiFetch<SiteFacts>(sitePath(site.name, "/facts"))]);
      return aboutOf(now, more);
    },
    differ: (was, theirs) => [
      ...(was.description !== theirs.description ? [{ label: "Description", theirs: theirs.description || "None" }] : []),
      ...(was.owner !== theirs.owner ? [{ label: "Owner", theirs: theirs.owner }] : []),
    ],
    onTheirs: (theirs) => { setDescription(theirs.description); setOwner(theirs.owner); },
  });
  const moved = owner !== site.owner_email;
  const send = () =>
    change.mutate({
      version: saved.based.version || undefined, description: description.trim(),
      ...(moved && owner && { owner_email: owner, keep_previous_owner: keep }),
    }, { onSuccess: ({ undo }) => { onClose(); done("Changes saved", undo); }, onError: (e) => void saved.caught(e) });
  return (
    <FormSheet title="Edit description and owner" about={site.name} act="Save" acting="Saving…" fault="The changes could not be saved" dirty={description !== site.description || moved} busy={change.isPending} error={change.error} note={saved.note} onSubmit={send} onClose={onClose}>
      <TextAreaField label="Description" help="Shown in the list of sites and in search results." max={DESCRIPTION_MAX} value={description} onChange={setDescription} />
      <PickOneField
        label="Owner"
        required
        help="The owner can add people who manage the site and make domains public. Only an administrator can delete the site."
        source={people}
        known={[{ id: site.owner_email, name: before, email: site.owner_email }]}
        value={owner}
        onChange={setOwner}
      />
      {moved && owner && <CheckField label={`${mine ? "You" : before} can still manage the site`} help={`Otherwise ${mine ? "you lose" : `${before} loses`} access to the private addresses of the site.`} value={keep} onChange={setKeep} />}
    </FormSheet>
  );
}

export const ProjectSheet = ({ site, onClose, onNavigate }: DialogProps) => <AddToProjectDialog kind="site" items={[{ id: site.name, name: site.name }]} onClose={onClose} onNavigate={onNavigate} />;

interface CopyPlan {
  from: { environment: string; release: number; files: number }[];
}

export function LikeSheet({ site, onClose, onNavigate }: DialogProps) {
  const [name, setName] = useState("");
  const [from, setFrom] = useState<string | null>(null);
  const check = useCheckedName(name);
  const qc = useQueryClient();
  const plan = useQuery({ queryKey: ["sites", site.name, "copy-plan"], retry: false, queryFn: () => apiFetch<CopyPlan>(sitePath(site.name, "/copies/plan")) });
  const starts = plan.data?.from ?? [];
  const chosen = from ?? starts[0]?.environment ?? null;
  const make = useMutation({ mutationFn: () => post<Site>(sitePath(site.name, "/copies"), { name: name.trim(), description: "", from: chosen }) });
  const send = () =>
    make.mutate(undefined, {
      onSuccess: (made) => {
        void qc.invalidateQueries({ queryKey: SITES });
        onClose();
        onNavigate(toSite(made.name));
        toast({ text: `${quoted(made.name)} created` });
      },
    });
  return (
    <FormSheet title="Duplicate site" about={site.name} act="Create site" acting="Copying the files…" fault="The site could not be created" dirty={name !== ""} busy={make.isPending} error={make.error} onSubmit={send} onClose={onClose}>
      <p>You will own the new site, and it is private until you share it. Domains, applications and access are not copied.</p>
      <CheckedField label="Name" required example="Harbor events" help="The name is part of the address and cannot be changed later." value={name} onChange={(v) => { make.reset(); setName(v); }} refusal={check?.refusal} />
      <NameResult check={check} />
      {plan.isError && <p role="alert" className="text-destructive">{wordsOf(plan.error)}</p>}
      {starts.length > 0 && <RadioField label="Copy files from" value={chosen} onChange={setFrom} options={starts.map((s) => ({ value: s.environment, label: s.environment, help: `Release ${s.release}, ${plural(s.files, "file")}` }))} />}
    </FormSheet>
  );
}

const FEW = 4;

/** Every address that stops working with the site. */
function Addresses({ list }: { list: string[] }) {
  const [all, setAll] = useState(false);
  return (
    <div className="grid justify-items-start gap-1">
      <p className="font-semibold">{plural(list.length, "address", "addresses")} {list.length === 1 ? "stops" : "stop"} working:</p>
      <ul className="grid list-disc gap-0.5 pl-5">{(all ? list : list.slice(0, FEW)).map((a) => <li key={a} className="wrap-anywhere">{a}</li>)}</ul>
      {list.length > FEW && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${list.length}`}</Button>}
    </div>
  );
}

const sayGone = (releases = 0) => `The site goes offline. ${releases > 0 ? `Its ${plural(releases, "release")} and all files are` : "It is"} deleted permanently.`;

export function DeleteSheet({ site, facts, onClose, onNavigate }: DialogProps) {
  const [typed, setTyped] = useState("");
  const qc = useQueryClient();
  const open = useQuery({ queryKey: ["sites", site.name, "branches", "open"], retry: false, enabled: !site.branch, queryFn: () => apiFetch<ServerList<{ name: string }>>(sitePath(site.name, "/branches/list?f.state=open&per_page=1")) });
  const remove = useMutation({ mutationFn: () => deleteSite(site.name) });
  const addresses = [...new Set([...site.domains.map((d) => d.hostname), ...Object.values(site.pages_addresses).filter(Boolean).map(bareAddress)])];
  const branches = open.data?.total ?? 0;
  const send = () =>
    remove.mutate(undefined, {
      onSuccess: () => {
        onClose();
        onNavigate("/sites");
        qc.removeQueries({ queryKey: ["sites", site.name] });
        void qc.invalidateQueries({ queryKey: SITES });
        toast({ text: `${quoted(site.name)} deleted` });
      },
    });
  return (
    <FormSheet title={`Delete site ${quoted(site.name)}?`} act="Delete site" acting="Deleting…" fault="The site could not be deleted" danger dirty={typed !== ""} busy={remove.isPending} error={remove.error} onSubmit={send} onClose={onClose}>
      <p role="status">{facts ? sayGone(facts.releases) : "Loading releases…"}</p>
      <Addresses list={addresses} />
      {(site.applications ?? []).length > 0 && <p>{plural(site.applications!.length, "application")} {site.applications!.length === 1 ? "uses" : "use"} this site: {site.applications!.map((a) => a.name).join(", ")}.</p>}
      {branches > 0 && <p>{plural(branches, "open branch", "open branches")} can no longer be released into it.</p>}
      <TextField label={`Type ${site.name} to confirm`} required missing="Enter the name of the site." value={typed} onChange={setTyped} check={(v) => (v.trim() === site.name ? "" : `Enter exactly: ${site.name}`)} />
    </FormSheet>
  );
}

export function CloseBranchSheet({ site, onClose }: DialogProps) {
  const done = useSiteDone(site.name);
  const close = useMutation({ mutationFn: () => post(sitePath(site.name, "/branch/close")) });
  return (
    <AskSheet title={`Close branch ${quoted(site.name)}?`} act="Close branch" no="Cancel" danger busy={close.isPending && "Closing…"} failure={close.error && `The branch could not be closed: ${close.error.message}`} onClose={onClose} onAct={() => close.mutate(undefined, { onSuccess: () => { onClose(); done("Branch closed"); } })}>
      <p>The branch will not be released into {site.branch?.original ?? "the site it came from"}. After closing, it can no longer be changed or released.</p>
      <p>You can still view its releases and files.</p>
    </AskSheet>
  );
}
