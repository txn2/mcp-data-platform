import { useState, type ComponentType, type ReactNode } from "react";

import { useSiteDone } from "@/api/sites/base";
import { useChangeEnvironment, waits, type EnvironmentChange } from "@/api/sites/environments";
import type { FolderPlace, MayRelease, ServedFolder, Site, SiteEnvironment, SiteFacts } from "@/api/sites/site";
import { RadioField } from "@/components/ui/choice-field";
import { NumberField } from "@/components/ui/quantity-field";
import { Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import { listed } from "@/lib/peopleWords";
import { plural, sayCount } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { FolderField } from "../FolderField";
import { FormSheet } from "../FormSheet";

export interface SettingProps {
  site: Site;
  environment: SiteEnvironment;
  facts?: SiteFacts;
  version?: string;
  /** The folder that is changed. */
  folder?: ServedFolder;
  onClose: () => void;
}

/** One setting is changed with one form. A folder's key names its place in the site. */
export type SettingKey = "open" | "sign" | "who" | "keep" | "speed" | `folder:${string}`;

/** Saves one setting, or asks an administrator for it. */
function Setting({ props, title, about, dirty, asks, change, say, children }: { props: SettingProps; title: string; about?: string; dirty: boolean; asks?: boolean; change: () => EnvironmentChange; say: string; children: ReactNode }) {
  const { site, environment, version, onClose } = props;
  const save = useChangeEnvironment(site.name);
  const done = useSiteDone(site.name);
  const send = () => {
    // Nothing was changed, so nothing is sent and nothing is said.
    if (!dirty) return onClose();
    save.mutate({ ...change(), name: environment.name, version }, { onSuccess: (a) => { onClose(); done(waits(a) ? "Approval requested" : say, a.undo); } });
  };
  return <FormSheet title={title} about={about} act={asks ? "Request approval" : "Save"} acting="Saving…" fault="This was not saved" dirty={dirty} busy={save.isPending} error={save.error} onSubmit={send} onClose={onClose}>{children}</FormSheet>;
}

const useAdmin = () => useAuthStore((s) => s.user?.is_admin ?? false);

function OpenForm(props: SettingProps) {
  const e = props.environment;
  const [value, setValue] = useState(e.internal_view ? "all" : "some");
  const all = value === "all";
  const people = props.facts?.internal_people;
  return (
    <Setting props={props} title={`Who can open ${e.name}`} dirty={all !== e.internal_view} change={() => ({ internal_view: all })} say={all ? `Everyone in the organization can open ${e.name}` : `${e.name} opens only for people it is shared with`}>
      <RadioField label="Open to" value={value} onChange={setValue} options={[{ value: "some", label: "Only people it is shared with", help: "People who manage the site can always open it." }, { value: "all", label: "Everyone in the organization", help: `${people === undefined ? "" : `${plural(people, "person", "people")}. `}People from outside are not included.` }]} />
      {e.public_domains.length > 0 && <p className="text-muted-foreground wrap-anywhere">Anyone can open {listed(e.public_domains)}, because this domain is public. Change that in Domains.</p>}
    </Setting>
  );
}

function SignForm(props: SettingProps) {
  const e = props.environment;
  const now = e.access ?? "platform";
  const [value, setValue] = useState<"platform" | "application">(now);
  const asks = !useAdmin() && e.requires_approval && value === "application";
  const app = e.application?.name ?? "the application";
  return (
    <Setting props={props} title={`Sign-in for ${e.name}`} dirty={value !== now} asks={asks} change={() => ({ access: value })} say="Sign-in changed">
      <RadioField label="People sign in" value={value} onChange={setValue} options={[{ value: "platform", label: "With a portal account", help: "Administrators and the people it is shared with." }, { value: "application", label: `With the sign-in of the application “${app}”`, help: `Anyone who can sign in to the application can open ${e.name}. They do not need a portal account.` }]} />
      {value === "application" && value !== now && <Note tone="warn" title={`${e.name} will be open to everyone who can sign in to ${app}.`}>Sharing with people and teams has no effect then.{asks && " An administrator decides about this change."}</Note>}
    </Setting>
  );
}

function WhoForm(props: SettingProps) {
  const e = props.environment;
  const admin = useAdmin();
  const [value, setValue] = useState<MayRelease>(e.who_may_release);
  return (
    <Setting props={props} title={`Releases to ${e.name}`} dirty={value !== e.who_may_release} change={() => ({ who_may_release: value })} say={value === "people" ? `Only people can release to ${e.name}` : `Assistants can release to ${e.name} without asking`}>
      <RadioField label="Who can release" value={value} onChange={setValue} options={[{ value: "people", label: "People only", help: "A release by an assistant waits until a person approves it." }, { value: "anyone", label: "People and assistants", help: "They can release without asking anyone.", reason: admin || e.who_may_release === "anyone" ? undefined : "Only an administrator can choose this." }]} />
      {value === "anyone" && <Note tone="warn" title={`Each assistant that works for a person who manages this site can change ${e.name}.`}>Making an address public still needs a person.</Note>}
    </Setting>
  );
}

type Keep = "default" | "number" | "all";
const keepOf = (e: SiteEnvironment): Keep => (e.keep_releases_default ? "default" : e.keep_releases === 0 ? "all" : "number");

/** What is sent and said for each way of keeping releases. */
const KEEPS: Record<Keep, { asked: (n: number) => string; say: (name: string, n: number) => string }> = {
  default: { asked: () => "default", say: (name) => `${name} keeps the releases the portal sets` },
  number: { asked: String, say: (name, n) => `${name} keeps its last ${plural(n, "release")}` },
  all: { asked: () => "0", say: (name) => `${name} keeps all its releases` },
};

function sayUsual(usual?: number): string | undefined {
  if (usual === undefined) return undefined;
  return usual === 0 ? "All releases" : `The last ${sayCount(usual)} releases`;
}

function KeepForm(props: SettingProps) {
  const { site, environment: e } = props;
  const [value, setValue] = useState<Keep>(keepOf(e));
  const [number, setNumber] = useState<number | null>(e.keep_releases || 50);
  // The portal's own number is only known from an environment that follows it.
  const usual = site.environments.find((x) => x.keep_releases_default)?.keep_releases;
  const n = number ?? 0;
  const keeps = { all: 0, default: usual ?? 0, number: n }[value];
  const same = value === keepOf(e) && (value !== "number" || number === e.keep_releases);
  return (
    <Setting props={props} title="Releases to keep" about={e.name} dirty={!same} change={() => ({ keep_releases: KEEPS[value].asked(n) })} say={KEEPS[value].say(e.name, n)}>
      <p>You can roll back to each release that is kept. Older releases are deleted once a day.</p>
      <RadioField
        label="Keep"
        value={value}
        onChange={setValue}
        options={[{ value: "default", label: "The setting of this portal", help: sayUsual(usual) }, { value: "number", label: "Another number" }, { value: "all", label: "All releases", help: "No release is deleted." }]}
        under={{ number: <NumberField label="Number of releases" required min={1} max={100_000} value={number} onChange={setNumber} /> }}
      />
      {!same && keeps > 0 && <Lost n={e.releases_kept - keeps} />}
    </Setting>
  );
}

function Lost({ n }: { n: number }) {
  if (n <= 0) return null;
  const them = n === 1 ? "it" : "them";
  return <Note tone="warn" title={`${plural(n, "release")} will be deleted permanently`}>This happens at the next daily cleanup, unless something else still needs {them}, such as another environment, an application, an open branch or a waiting approval. You can then no longer roll back to {them}.</Note>;
}

const DELAYS = [["0", "Never", "Visitors see each change at once."], ["5", "For 5 seconds"], ["10", "For 10 seconds"], ["30", "For 30 seconds"], ["60", "For 1 minute"]] as const;

function SpeedForm(props: SettingProps) {
  const now = String(props.environment.shared_cache_seconds ?? 0);
  const [value, setValue] = useState(now);
  const known = DELAYS.some(([v]) => v === now) ? DELAYS : [...DELAYS, [now, `For ${now} seconds`] as const];
  const words = value === "60" ? "1 minute" : `${value} seconds`;
  return (
    <Setting props={props} title="Copies kept by delivery networks" about={props.environment.name} dirty={value !== now} change={() => ({ shared_cache_seconds: Number(value) })} say={value === "0" ? "No copies are kept" : `Copies are kept for ${words}`}>
      <p>A delivery network keeps copies of public pages near the visitors, so the pages load faster. A visitor can see an old copy until it expires.</p>
      <RadioField label="Keep a copy" value={value} onChange={setValue} options={known.map(([v, label, help]) => ({ value: v, label, help }))} />
      {value !== "0" && <Note tone="warn" title={`A change can take ${words} to appear.`}>After a rollback, or after you make a domain private, visitors can see the earlier page for the same time.</Note>}
    </Setting>
  );
}

type Place = Omit<FolderPlace, "content">;

function FolderForm(props: SettingProps) {
  return props.folder ? <OwnFolder {...props} now={props.folder} /> : null;
}

/** Null: the folder that the whole site shows. */
type Own = { place: Place | null; pages: boolean } | null;

const isSame = (a: Place | null, b: Place) => a?.folder === b.folder && a.scope_id === b.scope_id && a.scope === b.scope;
const ownOf = (f: ServedFolder): Own => (f.own ? { place: f, pages: f.content } : null);

function isChanged(own: Own, now: ServedFolder): boolean {
  if (!own || !now.own) return Boolean(own) !== Boolean(now.own);
  return !isSame(own.place, now) || own.pages !== now.content;
}

function mediaOf(prefix: string, own: Own) {
  if (!own?.place) return { prefix };
  const { scope, scope_id, folder } = own.place;
  return { prefix, scope, scope_id, folder, content: own.pages };
}

function OwnFolder({ now, ...props }: SettingProps & { now: ServedFolder }) {
  const { site, environment: e } = props;
  const shared = site.environments.flatMap((x) => x.folders ?? []).find((f) => f.prefix === now.prefix && !f.own);
  const [value, setValue] = useState(now.own ? "own" : "site");
  const [chosen, setChosen] = useState(ownOf(now) ?? { place: null, pages: now.content });
  const [reason, setReason] = useState("");
  const asks = !useAdmin() && e.requires_approval;
  const own = value === "own" ? chosen : null;
  return (
    <Setting
      props={props}
      title={`Folder for ${now.prefix}`}
      about={`in ${e.name}`}
      dirty={isChanged(own, now)}
      asks={asks}
      change={() => ({ media: [mediaOf(now.prefix, own)], ...(asks && { reason: reason.trim() }) })}
      say="Folder changed"
    >
      <RadioField label="Folder" value={value} onChange={setValue} options={[{ value: "site", label: "Same as the site", help: shared?.folder }, { value: "own", label: `Another folder, only for ${e.name}` }]} />
      {own && (
        <>
          <FolderField value={own.place} onChange={(place) => setChosen({ ...own, place })} />
          <RadioField label="Files in this folder" value={own.pages ? "pages" : "files"} onChange={(as) => setChosen({ ...own, pages: as === "pages" })} options={[{ value: "pages", label: "Each file becomes a page", help: "The templates of the site give the pages their look." }, { value: "files", label: "Files are shown unchanged", help: "For pictures, documents and downloads." }]} />
        </>
      )}
      {asks && <TextAreaField label="Reason" max={2000} help={`An administrator decides. Until then, ${e.name} uses the folder it has.`} value={reason} onChange={setReason} />}
    </Setting>
  );
}

export const SETTING_FORMS: Record<"open" | "sign" | "who" | "keep" | "speed" | "folder", ComponentType<SettingProps>> = { open: OpenForm, sign: SignForm, who: WhoForm, keep: KeepForm, speed: SpeedForm, folder: FolderForm };
