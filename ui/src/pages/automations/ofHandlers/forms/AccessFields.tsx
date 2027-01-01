import type { Access } from "@/api/automations/endpoints";
import { useBotChecks } from "@/api/admin/hooks/botCheck";
import { ChecksField, RadioField } from "@/components/ui/choice-field";
import { LoadingRows, Note, NotLoaded } from "@/components/ui/say";
import { sayCount } from "@/lib/values";
import { Texts } from "@/pages/settings/section/Texts";
import { METHODS } from "../../endpoints/endpointWords";
import { BotCheckField, CallersField } from "../../endpoints/fields";
import type { AddressDraft } from "./addressDraft";

// Who can call an endpoint, or open a form (#3411).

export interface DraftProps {
  d: AddressDraft;
  set: (change: Partial<AddressDraft>) => void;
}

export interface Rights {
  form: boolean;
  admin: boolean;
  /** How it is now. What it has already can stay. */
  now?: string;
  /** The automation belongs to an application. */
  inApplication: boolean;
  /** An administrator approved a version of the form for everyone. */
  approved: boolean;
}

const ONLY_ADMIN = "Only an administrator can select this.";

function whyNot({ form, admin, now, inApplication, approved }: Rights, checks: number | undefined): Partial<Record<Access, string>> {
  const approval = approved ? undefined : "An administrator has to approve the form first. Publish it for people who are signed in, then ask.";
  const never: Partial<Record<Access, string>> = {
    application: !inApplication ? "The automation has to be part of an application." : admin ? undefined : ONLY_ADMIN,
    bot_check: !admin ? ONLY_ADMIN : checks === 0 ? "No bot check is set up. An administrator adds one in Settings, Bot protection." : undefined,
    public: admin ? undefined : form ? approval : ONLY_ADMIN,
  };
  return { ...never, ...(now && { [now]: undefined }) };
}

const HELP = {
  endpoint: { all: "Everyone with an account in this portal except people outside your organization, programs with a key, or only some of them.", public: "Everyone who knows the address, also automatic programs. Only for data that everybody may see." },
  form: { all: "Everyone with an account in this portal except people outside your organization, or only some.", public: "Everyone who knows the address, also automatic programs." },
};

const optionsOf = (rights: Rights, checks: number | undefined): { value: Access; label: string; help: string; reason?: string }[] => {
  const help = HELP[rights.form ? "form" : "endpoint"];
  const not = whyNot(rights, checks);
  return [
    { value: "authenticated", label: rights.form ? "People who are signed in" : "People who are signed in, and API keys", help: help.all },
    { value: "application", label: "People who are signed in to the application", help: "They sign in with the sign-in service of the application. They need no account in this portal.", reason: not.application },
    { value: "bot_check", label: "Anyone, after a bot check", help: "Stops most automatic programs. Good for a public website.", reason: not.bot_check },
    { value: "public", label: "Anyone, without a check", help: help.public, reason: not.public },
  ];
};

function Signed({ d, set, form, automation }: DraftProps & { form: boolean; automation: string }) {
  const none = d.who === "some" && d.callers.length === 0;
  return (
    <>
      <RadioField
        label={form ? "Which people" : "Which people and keys"}
        value={d.who}
        onChange={(who) => set({ who })}
        options={[{ value: "all", label: "All of them" }, { value: "some", label: "Only these" }]}
        under={{ some: <CallersField automation={automation} value={d.callers} onChange={(callers) => set({ callers })} help={none ? undefined : "Administrators always can."} /> }}
      />
      {none && <Note tone="warn" title="No one is selected.">Only administrators can {form ? "open" : "call"} it.</Note>}
    </>
  );
}

const noSpaces = (text: string) => (/\s/.test(text.trim()) ? "It can have no spaces." : "");

function Checked({ d, set, form }: DraftProps & { form: boolean }) {
  // Only what callers may do at all can be checked.
  const offered = METHODS.filter((m) => d.methods.includes(m.value));
  return (
    <>
      <BotCheckField value={d.check} onChange={(check) => set({ check })} />
      {!form && (
        <RadioField
          label="Check"
          value={d.checked}
          onChange={(checked) => set({ checked })}
          options={[{ value: "all", label: "Every request" }, { value: "some", label: "Only some", help: "For example only POST, so that people can open a page without a check." }]}
          under={{ some: <ChecksField label="Requests that are checked" required help="Select at least one, or check every request." value={d.checkedMethods.filter((m) => d.methods.includes(m))} onChange={(checkedMethods) => set({ checkedMethods })} options={offered} /> }}
        />
      )}
    </>
  );
}

/** Which version of a form an administrator approved for everyone, and which one is the newest. */
export interface Stand {
  /** 0 for none, and nothing while it is not known. */
  approved?: number;
  onRetry?: () => void;
  /** The one that is served. */
  version: number;
  newest: number;
  isNew: boolean;
}

/** For whom an administrator approves a version. */
export const forWhom = (access: Access): string => (access === "application" ? "people who sign in to the application" : "everyone");

/** The first approval is given with the save. Later versions are looked at one by one. */
function Approval({ approved, version, newest, isNew, onRetry, access }: Stand & { access: Access }) {
  if (approved === undefined) return onRetry ? <NotLoaded small what="Which version is approved" still="It cannot be saved without that." onRetry={onRetry} /> : <LoadingRows rows={1} />;
  if (approved === 0) return <Note title={`When you ${isNew ? "publish" : "save"} it, you also approve version ${sayCount(version)} for ${forWhom(access)}.`}>{version < newest && `The application runs version ${sayCount(version)}. Version ${sayCount(newest)} is newer and not in its release yet. `}Later versions need a new approval.</Note>;
  return approved < version ? <Note title={`${access === "application" ? "People who sign in to the application get" : "Everyone gets"} version ${sayCount(approved)}.`}>Version {sayCount(version)} needs an approval of its own. The page of the form shows where to give it.</Note> : null;
}

export function AccessFields({ d, set, rights, automation, stand }: DraftProps & { rights: Rights; automation: string; stand?: Stand }) {
  const checks = useBotChecks(rights.admin).data?.checks.filter((c) => c.usable).length;
  return (
    <>
      <RadioField label={rights.form ? "Who can open it" : "Who can call it"} required value={d.access} onChange={(access) => set({ access })} options={optionsOf(rights, checks)} />
      {stand && <Approval {...stand} access={d.access} />}
      {d.access === "authenticated" && <Signed d={d} set={set} form={rights.form} automation={automation} />}
      {d.access === "application" && <Texts label="Also accept tokens for" one="name" max={50} placeholder="partner-portal-api" check={noSpaces} help="For other websites and programs that use the same sign-in service. Enter the name under which each one is registered there, also called the audience. If the list is empty, only people who signed in to the application can call it." value={d.audiences} onChange={(audiences) => set({ audiences })} />}
      {d.access === "bot_check" && <Checked d={d} set={set} form={rights.form} />}
    </>
  );
}
