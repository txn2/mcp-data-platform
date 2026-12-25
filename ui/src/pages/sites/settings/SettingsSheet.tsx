import { useState, type ReactNode } from "react";
import { Lock } from "lucide-react";

import { useSiteDone } from "@/api/sites/base";
import { useChangeEnvironment } from "@/api/sites/environments";
import { DEV, environmentOf, useSiteRequests, type ServedFolder, type Site, type SiteEnvironment } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { listed } from "@/lib/peopleWords";
import { plural, sayCount } from "@/lib/values";
import { AskSheet } from "@/pages/projects/frame/AskSheet";
import { useAuthStore } from "@/stores/auth";
import type { DialogProps } from "../frame/dialogs";
import { LibraryName } from "../FolderField";
import { toSite, wordsOf, sayDelay } from "../words";
import { SETTING_FORMS, type SettingKey } from "./settingForms";
import { versionOf } from "../environments/names";
import { sayCounted } from "../environments/openTo";

// The settings of one environment (#3382). Each is changed by itself, so a
// refusal stands beside what was refused.

const FEW = 4;

type Open = SettingKey | "approval";

export function SettingsSheet(props: DialogProps) {
  const { site, asked, onClose } = props;
  const e = environmentOf(site, asked.environment ?? "");
  const [open, setOpen] = useState<Open | null>(null);
  if (!e) return null;
  return (
    <Sheet open onClose={onClose} title={`Settings of ${e.name}`} about={site.name} footer={<Button type="button" onClick={onClose}>Close</Button>}>
      <Waiting site={site} environment={e} />
      <Access {...props} environment={e} onOpen={setOpen} />
      <Group title="Releases">
        <Releases site={site} environment={e} onOpen={setOpen} />
      </Group>
      <Folders site={site} environment={e} onOpen={(prefix) => setOpen(`folder:${prefix}`)} />
      <Speed environment={e} onOpen={setOpen} />
      {open && <OpenForm {...props} environment={e} open={open} onClose={() => setOpen(null)} />}
    </Sheet>
  );
}

/** The window of one setting. */
function OpenForm({ site, facts, environment: e, open, onClose }: Pick<DialogProps, "site" | "facts" | "onClose"> & { environment: SiteEnvironment; open: Open }) {
  if (open === "approval") return <ApprovalOff site={site} environment={e} onClose={onClose} />;
  const Form = SETTING_FORMS[open.split(":")[0] as keyof typeof SETTING_FORMS];
  const folder = open.startsWith("folder:") ? e.folders?.find((f) => f.prefix === open.slice(7)) : undefined;
  return <Form site={site} environment={e} folder={folder} facts={facts} version={versionOf(facts, e.name)} onClose={onClose} />;
}

function sayOpenTo(e: SiteEnvironment): string {
  if (e.public_domains.length > 0) return `Anyone, at ${e.public_domains[0]}`;
  return e.internal_view ? "Everyone in the organization" : "Only people it is shared with";
}

function Access({ site, facts, environment: e, onClose, onNavigate, onOpen }: DialogProps & { environment: SiteEnvironment; onOpen: (open: Open) => void }) {
  const shared = facts?.environments.find((f) => f.name === e.name)?.openers;
  return (
    <Group title="Access">
      <Setting label="Open to" value={sayOpenTo(e)} help={openHelp(e, facts?.internal_people, sayCounted(shared))} act={() => onOpen("open")} />
      <SignIn environment={e} onOpen={() => onOpen("sign")} />
      {e.public_domains.length > 0 && <Setting label="Domains" value={listed(e.public_domains)} help={`Anyone can open ${e.public_domains.length === 1 ? "this address" : "these addresses"} without signing in.`} act={() => { onClose(); onNavigate(toSite(site.name, "/domains")); }} word="Open Domains" />}
    </Group>
  );
}

function SignIn({ environment: { access, application }, onOpen }: { environment: SiteEnvironment; onOpen: () => void }) {
  if (access === "application") return <Setting label="Sign-in" value={`With the sign-in of the application ${application?.name ?? ""}`} help="People do not need a portal account." act={onOpen} />;
  return <Setting label="Sign-in" value="With a portal account" act={application && onOpen} />;
}

function Speed({ environment: e, onOpen }: { environment: SiteEnvironment; onOpen: (open: Open) => void }) {
  const kept = e.shared_cache_seconds ? sayDelay(e.shared_cache_seconds) : "";
  if (e.name === DEV && !kept) return null;
  return (
    <Group title="Speed">
      <Setting label="Copies kept by delivery networks" value={kept ? `For up to ${kept}` : "None"} help={kept ? `Public pages load faster. A change can take ${kept} to appear.` : "Visitors see each change at once."} act={() => onOpen("speed")} />
    </Group>
  );
}

function openHelp(e: SiteEnvironment, internal: number | undefined, shared: string[]) {
  if (e.public_domains.length > 0) return `At its other addresses: ${e.internal_view ? "everyone in the organization" : listed(shared) || "only people it is shared with"}.`;
  if (e.internal_view) return `${internal === undefined ? "" : `${plural(internal, "person", "people")}. `}People from outside are not included.`;
  return shared.length > 0 && `${listed(shared)} can open it.`;
}

function Waiting({ site, environment }: { site: Site; environment: SiteEnvironment }) {
  const waiting = (useSiteRequests(site.name).data?.items ?? []).filter((r) => r.status === "pending" && r.environment === environment.name);
  return (
    <>
      {waiting.some((r) => r.kind === "folder") && <Note tone="warn" title="Another folder waits for approval.">Until then, {environment.name} uses the folder it has.</Note>}
      {waiting.some((r) => r.kind === "application_sign_in") && <Note tone="warn" title="The other sign-in waits for approval.">Until then, people sign in with their portal account.</Note>}
    </>
  );
}

function Group({ title, children }: { title: ReactNode; children: ReactNode }) {
  return <section className="grid grid-cols-[minmax(0,1fr)]"><h3 className="font-semibold">{title}</h3><ul>{children}</ul></section>;
}

function Setting({ label, value, help, act, word = "Change…", locked }: { label: string; value: ReactNode; help?: ReactNode; act?: () => void; word?: string; /** Who can change it, for somebody who cannot. */ locked?: string }) {
  return (
    <li className="flex items-start gap-3 border-b py-2 last:border-b-0">
      <div className="grid min-w-0 flex-1 gap-0.5 wrap-anywhere">
        <span className="text-muted-foreground">{label}</span>
        <span className="font-medium">{value}</span>
        {help && <span className="text-muted-foreground">{help}</span>}
        {locked && <span className="flex items-center gap-1 text-muted-foreground"><Lock aria-hidden className="size-3.25 shrink-0" />{locked}</span>}
      </div>
      {act && !locked && <Button type="button" variant="outline" aria-label={`${word.replace("…", "")}: ${label}`} onClick={act}>{word}</Button>}
    </li>
  );
}

function Releases({ site, environment: e, onOpen }: { site: Site; environment: SiteEnvironment; onOpen: (open: Open) => void }) {
  const admin = useAuthStore((s) => s.user?.is_admin ?? false);
  const people = e.who_may_release === "people";
  const keeps = e.keep_releases === 0 ? "All" : e.keep_releases_default ? `The last ${sayCount(e.keep_releases)}, the setting of this portal` : `The last ${sayCount(e.keep_releases)}`;
  return (
    <>
      {e.name === DEV
        ? <Setting label="Releases by" value="People and assistants" help="Changes are made in dev, so this cannot be changed." />
        : <Setting label="Releases by" value={people ? "People only" : "People and assistants"} help={people ? "A release by an assistant waits until a person approves it." : "Assistants can release without asking anyone. Automations never release."} act={() => onOpen("who")} />}
      {e.requires_approval && <Setting label="Approval" value="An administrator approves each release" help="This is an older setting. New environments use “Releases by” instead." act={() => onOpen("approval")} word="Turn off…" locked={admin ? undefined : "Only an administrator can turn this off."} />}
      <Setting label="Releases to keep" value={keeps} help={`${plural(e.releases_kept, "release")} ${e.releases_kept === 1 ? "is" : "are"} kept now. You can roll back to them.`} act={() => onOpen("keep")} locked={site.permissions.own ? undefined : "Only the owner or an administrator can change this."} />
    </>
  );
}

function Folders({ environment, onOpen }: { site: Site; environment: SiteEnvironment; onOpen: (prefix: string) => void }) {
  const [all, setAll] = useState(false);
  const folders = environment.folders ?? [];
  if (folders.length === 0) return null;
  return (
    <section className="grid grid-cols-[minmax(0,1fr)]">
      <h3 className="font-semibold">Folders from Resources <span className="font-normal text-muted-foreground">{folders.length}</span></h3>
      <p className="text-muted-foreground">The site shows files from these folders. Promoting or rolling back does not change them.</p>
      <ul>{(all ? folders : folders.slice(0, FEW)).map((f) => <Setting key={f.prefix} label={f.prefix} value={<FolderWords folder={f} />} help={`${f.own ? `Only in ${environment.name}` : "Same as the site"}. ${f.content ? "Each file becomes a page." : "Files are shown unchanged."}`} act={() => onOpen(f.prefix)} />)}</ul>
      {folders.length > FEW && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${folders.length}`}</Button>}
    </section>
  );
}

const FolderWords = ({ folder }: { folder: ServedFolder }) => <>{folder.folder} in <LibraryName place={folder} /></>;

function ApprovalOff({ site, environment: e, onClose }: { site: Site; environment: SiteEnvironment; onClose: () => void }) {
  const change = useChangeEnvironment(site.name);
  const done = useSiteDone(site.name);
  return (
    <AskSheet title={`Turn off the approval of releases to ${e.name}?`} act="Turn off" no="Keep it on" busy={change.isPending && "Turning it off…"} failure={change.error && `The approval was not turned off. ${wordsOf(change.error)}`} onClose={onClose} onAct={() => change.mutate({ name: e.name, requires_approval: false }, { onSuccess: () => { onClose(); done(`Releases to ${e.name} no longer need an approval`); } })}>
      <p>People who manage the site can then release to {e.name} without an administrator. {e.who_may_release === "people" ? "Assistants still have to ask a person." : "Assistants can release without asking."}</p>
      <p>This cannot be turned on again.</p>
    </AskSheet>
  );
}
