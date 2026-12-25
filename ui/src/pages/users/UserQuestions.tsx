import { useAccessCheck, useChangeAccess, type AccessCheck, type AccessChange, type AccessUser } from "@/api/admin/hooks/users";
import { Difference } from "@/components/patterns/Difference";
import { ConfirmDialog, type ConfirmDialogProps } from "@/components/ConfirmDialog";
import { Note } from "@/components/ui/say";
import { firstOf, nameOf } from "@/lib/peopleWords";
import { nameInTitle } from "@/lib/question";
import { plural } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";

interface AskProps {
  onClose: () => void;
  onDone?: () => void;
}

/** Asks before a change of access. The server says first what it does, and whether it can be done at all. */
function Ask({ change, version, said, failed, onClose, onDone, says, ...question }: AskProps & Omit<ConfirmDialogProps, "open" | "onOpenChange" | "description" | "onConfirm"> & {
  change: AccessChange;
  version?: string;
  said: string;
  failed: string;
  says: (check?: AccessCheck) => React.ReactNode;
}) {
  const check = useAccessCheck(change);
  const save = useChangeAccess(() => said);
  const run = async () => {
    await save.mutateAsync({ change, version }).catch((e: Error) => { throw new Error(`${failed}: ${e.message}.`); });
    onDone?.();
    onClose();
  };
  if (check.data?.refused) return <ConfirmDialog open onOpenChange={onClose} blocked title="Nobody would be an administrator" description={<p>{check.data.refused}</p>} />;
  return (
    <ConfirmDialog
      {...question}
      open
      onOpenChange={onClose}
      checking={check.isLoading}
      description={<div className="grid gap-2">{says(check.data)}{check.isError && <Note tone="warn" title="What this changes for them is not known.">The server did not answer.</Note>}</div>}
      onConfirm={run}
    />
  );
}

/** Stops everything for users at once, or gives it back. */
export function AskNoAccess({ users: asked, on, version, ...rest }: AskProps & { users: AccessUser[]; on: boolean; version?: string }) {
  const users = asked.filter((u) => Boolean(u.no_access) !== on);
  if (users.length === 0) return <ConfirmDialog open onOpenChange={rest.onClose} blocked title="Nothing to change" description={on ? "They have No access already." : "None of them has No access."} />;
  const one = users.length === 1 ? users[0]! : null;
  const name = one ? nameOf(one) : plural(users.length, "user");
  const words = { who: one ? nameInTitle(name, "user") : name, now: `${name} ${one ? "has" : "have"}`, name: one ? name : undefined };
  const same = { ...rest, version, name: words.name, change: { people: users.map((u) => u.email), no_access: on }, failed: "Nothing was changed" };
  const others = <LeftAsIs n={asked.length - users.length} />;
  if (on) return <AskStop {...same} users={users} words={words} others={others} />;
  return (
    <Ask {...same} title={`Clear No access for ${words.who}?`} confirmLabel="Clear No access" cancelLabel="Leave it" busyLabel="Clearing…" said={`${words.now} access again`}
      says={() => <><p>They have their access back from their next request, with the personas that they had.</p>{others}</>} />
  );
}

const LeftAsIs = ({ n }: { n: number }) => (n > 0 ? <p>{n === 1 ? "One of those you selected is left as it is." : `${n} of those you selected are left as they are.`}</p> : null);

function AskStop({ users, words, others, ...ask }: AskProps & { users: AccessUser[]; words: { who: string; now: string }; others: React.ReactNode; name?: string; change: AccessChange; version?: string; failed: string }) {
  const me = useAuthStore((s) => s.user?.email)?.toLowerCase();
  const mine = users.some((u) => [u.email, u.address, ...u.aliases].some((a) => a.toLowerCase() === me));
  const one = users.length === 1;
  return (
    <Ask
      {...ask}
      title={`Set ${words.who} to No access?`}
      confirmLabel="Set to No access"
      cancelLabel={one ? "Keep access" : "Keep their access"}
      busyLabel="Setting…"
      destructive
      said={`${words.now} No access now`}
      says={() => (
        <>
          {mine && <Note tone="warn" title={one ? "This is you." : "You are one of them."}>You lose access at once. Another administrator has to clear it.</Note>}
          {!one && <p>{firstOf(users.map(nameOf), 5)}</p>}
          <p>From their next request on, everything is refused: the portal, their assistants, their keys, the automations that they own or wrote, and their endpoints. It counts whatever roles they have.</p>
          <p>What they own stays, and so does what is shared with them. You can clear it again.</p>
          {others}
        </>
      )}
    />
  );
}

/** What someone loses with a persona or a role. */
function Loses({ check, noAccess }: { check?: AccessCheck; noAccess: boolean }) {
  const effect = check?.effect;
  if (!effect) return null;
  const none = effect.after.length === 0;
  if (noAccess) return <p>Nothing changes now: they have No access.{none && " Without a persona they cannot open the portal when it is cleared."}</p>;
  if (none && check.not_signed_in > 0) return <p>They will have no persona at their first sign-in, unless a role gives one.</p>;
  if (none) return <p>They have no other persona, so they can no longer open the portal, and their assistants lose access.</p>;
  return <Difference of={effect} none="Nothing else changes for them: their other personas allow the same." />;
}

export function AskRemovePersona({ user, version, persona, counts, roles, ...rest }: AskProps & { user: AccessUser; version?: string; persona: { name: string; display_name: string }; /** false when it has no effect now. */ counts: boolean; /** Roles that give it too. */ roles: string[] }) {
  return (
    <Ask
      {...rest}
      change={{ people: [user.email], remove_personas: [persona.name] }}
      version={version}
      title={`Remove the persona ${nameInTitle(persona.display_name, "persona")}?`}
      name={persona.display_name}
      confirmLabel="Remove"
      cancelLabel="Keep it"
      destructive
      said={`${persona.display_name} is removed from ${nameOf(user)}`}
      failed="Nothing was removed"
      says={(check) => {
        if (!counts) return <p>It does not count now, so nothing changes for {nameOf(user)}.</p>;
        if (roles.length) return <p>{nameOf(user)} keeps it, because the {roles.length === 1 ? "role" : "roles"} {firstOf(roles)} {roles.length === 1 ? "gives" : "give"} it too.</p>;
        return <Loses check={check} noAccess={Boolean(user.no_access)} />;
      }}
    />
  );
}

export function AskRemoveRole({ user, version, role, ...rest }: AskProps & { user: AccessUser; version?: string; role: string }) {
  return (
    <Ask
      {...rest}
      change={{ people: [user.email], remove_roles: [role] }}
      version={version}
      title={`Remove the role ${nameInTitle(role, "role")}?`}
      name={role}
      confirmLabel="Remove"
      cancelLabel="Keep it"
      destructive
      said={`The role is removed from ${nameOf(user)}`}
      failed="Nothing was removed"
      says={(check) => {
        const automations = check?.effect?.roles[0]?.automations ?? [];
        const same = check?.effect && check.effect.before.length === check.effect.after.length;
        return (
          <>
            {same ? <p>Their personas stay as they are.</p> : <Loses check={check} noAccess={Boolean(user.no_access)} />}
            {automations.length > 0 && <p>They can no longer run {firstOf(automations)}, unless it is shared with them in another way.</p>}
          </>
        );
      }}
    />
  );
}
