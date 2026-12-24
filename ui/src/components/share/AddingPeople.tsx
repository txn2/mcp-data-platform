import type { SharePermission } from "@/api/portal/types";
import { AccessRoleMenu } from "@/components/ui/access-role";
import { CheckField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import { guestNote, MAX_MESSAGE, SHARE_ROLES, tellThem, type Reach } from "./model";
import type { Recipient } from "./recipients";

/** What the Adding view holds while recipients are being chosen. */
export interface Draft {
  chips: Recipient[];
  permission: SharePermission;
  notify: boolean;
  message: string;
  /** The server's refusal of a recipient, by its key. */
  refused: Record<string, string>;
}

export const EMPTY_DRAFT: Draft = { chips: [], permission: "viewer", notify: true, message: "", refused: {} };

/** reachOf is how many people a list of recipients is. */
export function reachOf(chips: Recipient[]): Reach {
  return {
    people: chips.reduce((n, c) => n + (c.kind === "group" ? (c.count ?? 0) : 1), 0),
    guests: chips.filter((c) => c.kind === "guest").length,
  };
}

/** The sentence an editor who adds people reads (#2940). */
export const editorAdds = (owner: string): string => `People you add can view. ${owner}, the owner, decides who can edit.`;

/**
 * AddingPeople is what is settled for everyone being added (#2291): what they
 * can do, whether they are told, and the message with it. A guest can only
 * view, whatever the others get.
 */
export function AddingPeople({ draft, onDraft, isFile, owner }: {
  draft: Draft;
  onDraft: (d: Draft) => void;
  isFile: boolean;
  /** The owner's name, for an editor, who adds viewers only; absent for the owner. */
  owner?: string;
}) {
  const guests = draft.chips.filter((c) => c.kind === "guest").map((c) => c.name);
  const onlyGuests = guests.length > 0 && guests.length === draft.chips.length;
  const refused = draft.chips.filter((c) => draft.refused[c.key]);
  return (
    <>
      {refused.length > 0 && (
        <Note tone="error">
          {refused.map((c) => <p key={c.key} data-testid="share-refusal"><b><bdi>{c.name}</bdi></b> was not added. {draft.refused[c.key]}</p>)}
        </Note>
      )}
      {guests.length > 0 && (
        <Note><span data-testid="guest-note">{guestNote(guests, isFile, !onlyGuests && owner === undefined && draft.permission === "editor")}</span></Note>
      )}
      {owner !== undefined && <p className="text-muted-foreground">{editorAdds(owner)}</p>}
      {owner === undefined && !onlyGuests && <TheyCan value={draft.permission} guests={guests.length > 0} onChange={(permission) => onDraft({ ...draft, permission })} />}
      <CheckField label="Tell them" help={<span data-testid="tell-them">{tellThem(reachOf(draft.chips), draft.notify)}</span>} value={draft.notify} onChange={(notify) => onDraft({ ...draft, notify })} />
      {draft.notify && <TextAreaField label="Message" max={MAX_MESSAGE} value={draft.message} onChange={(message) => onDraft({ ...draft, message })} />}
    </>
  );
}

const DOES: Record<SharePermission, string> = {
  viewer: "They can open it, save a copy and leave feedback.",
  editor: "They can change it and save new versions.",
};

function TheyCan({ value, guests, onChange }: { value: SharePermission; guests: boolean; onChange: (p: SharePermission) => void }) {
  const roles = SHARE_ROLES.map((r) => (r.value === "editor" && guests ? { ...r, help: `${r.help} Guests can still only view.` } : r));
  return (
    <div className="grid min-w-0 justify-items-start gap-1">
      <span className="font-semibold">They can</span>
      <AccessRoleMenu label="What they can do" roles={roles} value={value} onChange={(v) => onChange(v as SharePermission)} className="w-full justify-between" />
      <span className="text-xs text-muted-foreground">{DOES[value]}</span>
    </div>
  );
}
