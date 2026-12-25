import type { UserPage } from "@/api/admin/hooks/users";
import { AddPersonas, AddRole } from "./AccessSheets";
import { AddAddress, MakeMain, RemoveAddress } from "./AddressSheets";
import { AskNoAccess, AskRemovePersona, AskRemoveRole } from "./UserQuestions";

/** What is being changed of one user. */
export type UserDoing =
  | { what: "personas" | "role" | "address" }
  | { what: "access"; on: boolean }
  | { what: "remove-persona"; persona: { name: string; display_name: string }; counts: boolean; roles: string[] }
  | { what: "remove-role"; role: string }
  | { what: "main" | "remove-address"; address: string };

/** The window over the page for what is being done. */
export function Doing({ user, doing, onClose }: { user: UserPage; doing: UserDoing; onClose: () => void }) {
  const props = { user, version: user.version, onClose };
  const byHand = [...user.personas.filter((p) => p.by_hand).map((p) => p.name), ...user.not_counted.map((n) => n.persona)];
  switch (doing.what) {
    case "personas": return <AddPersonas users={[user]} version={user.version} has={byHand} onClose={onClose} />;
    case "role": return <AddRole {...props} roles={user.sign_in_roles.map((r) => r.role)} here={user.here_roles.map((r) => r.role)} />;
    case "address": return <AddAddress user={user} onClose={onClose} />;
    case "access": return <AskNoAccess users={[user]} on={doing.on} version={user.version} onClose={onClose} />;
    case "remove-persona": return <AskRemovePersona {...props} {...doing} />;
    case "remove-role": return <AskRemoveRole {...props} role={doing.role} />;
    case "main": return <MakeMain user={user} address={doing.address} onClose={onClose} />;
    case "remove-address": return <RemoveAddress user={user} address={doing.address} onClose={onClose} />;
  }
}
