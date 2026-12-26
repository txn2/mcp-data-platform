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
  if (check.data?.refused) return <ConfirmDialog open onOpenChange={onClose} blocked title="At least one administrator is required" description={<p>{check.data.refused}</p>} />;
  return (
    <ConfirmDialog
      {...question}
      open
      onOpenChange={onClose}
      checking={check.isLoading}
      description={<div className="grid gap-2">{says(check.data)}{check.isError && <Note tone="warn" title="The effect of this change could not be checked.">The server did not respond.</Note>}</div>}
      onConfirm={run}
    />
  );
}

/** Stops everything for users at once, or gives it back. */
export function AskNoAccess({ users: asked, on, version, ...rest }: AskProps & { users: AccessUser[]; on: boolean; version?: string }) {
  const users = asked.filter((u) => Boolean(u.no_access) !== on);
  if (users.length === 0) return <ConfirmDialog open onOpenChange={rest.onClose} blocked title="Nothing to change" description={on ? "This user already has the status “No access”." : "None of these users has the status “No access”."} />;
  const one = users.length === 1 ? users[0]! : null;
  const name = one ? nameOf(one) : plural(users.length, "user");
  const words = { who: one ? nameInTitle(name, "user") : name, now: `${name} ${one ? "has" : "have"}`, name: one ? name : undefined };
  const same = { ...rest, version, name: words.name, change: { people: users.map((u) => u.email), no_access: on }, failed: "Nothing was changed" };
  const others = <LeftAsIs n={asked.length - users.length} />;
  if (on) return <AskStop {...same} users={users} words={words} others={others} />;
  return (
    <Ask {...same} title={`Restore access for ${words.who}?`} confirmLabel="Restore access" cancelLabel="Cancel" busyLabel="Restoring…" said={`${words.now} access again`}
      says={() => <><p>Access is restored from the next request, with the same personas as before.</p>{others}</>} />
  );
}

const LeftAsIs = ({ n }: { n: number }) => (n > 0 ? <p>{n === 1 ? "One of the selected users is not changed." : `${n} of the selected users are not changed.`}</p> : null);

function AskStop({ users, words, others, ...ask }: AskProps & { users: AccessUser[]; words: { who: string; now: string }; others: React.ReactNode; name?: string; change: AccessChange; version?: string; failed: string }) {
  const me = useAuthStore((s) => s.user?.email)?.toLowerCase();
  const mine = users.some((u) => [u.email, u.address, ...u.aliases].some((a) => a.toLowerCase() === me));
  const one = users.length === 1;
  return (
    <Ask
      {...ask}
      title={`Block access for ${words.who}?`}
      confirmLabel="Block access"
      cancelLabel="Cancel"
      busyLabel="Blocking…"
      destructive
      said={`${words.now} no access now`}
      says={() => (
        <>
          {mine && <Note tone="warn" title={one ? "You are blocking your own account." : "Your own account is included."}>You lose access immediately. Only another administrator can restore it.</Note>}
          {!one && <p>{firstOf(users.map(nameOf), 5)}</p>}
          <p>From the next request, everything is blocked, regardless of roles: the portal, assistants, keys, endpoints, and automations they own or wrote.</p>
          <p>Their items and everything shared with them are kept. You can restore access later.</p>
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
  if (noAccess) return <p>This has no effect while access is blocked.{none && " Without a persona they cannot open the portal when access is restored."}</p>;
  if (none && check.not_signed_in > 0) return <p>They will have no persona at their first sign-in, unless one of their roles assigns one.</p>;
  if (none) return <p>They have no other persona, so they can no longer open the portal, and their assistants lose access.</p>;
  return <Difference of={effect} none="No other changes: their other personas allow the same." />;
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
      cancelLabel="Cancel"
      destructive
      said={`${persona.display_name} was removed from ${nameOf(user)}`}
      failed="Nothing was removed"
      says={(check) => {
        if (!counts) return <p>This persona is not in effect, so nothing changes for {nameOf(user)}.</p>;
        if (roles.length) return <p>{nameOf(user)} keeps this persona, because the {roles.length === 1 ? "role" : "roles"} {firstOf(roles)} also {roles.length === 1 ? "assigns" : "assign"} it.</p>;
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
      cancelLabel="Cancel"
      destructive
      said={`The role was removed from ${nameOf(user)}`}
      failed="Nothing was removed"
      says={(check) => {
        const automations = check?.effect?.roles[0]?.automations ?? [];
        const same = check?.effect && check.effect.before.length === check.effect.after.length;
        return (
          <>
            {same ? <p>Their personas do not change.</p> : <Loses check={check} noAccess={Boolean(user.no_access)} />}
            {automations.length > 0 && <p>They can no longer run {firstOf(automations)}, unless it is shared with them another way.</p>}
          </>
        );
      }}
    />
  );
}
