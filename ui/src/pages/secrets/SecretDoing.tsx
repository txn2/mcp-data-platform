import { useSecretDetails, type SecretDetails, type SecretRow } from "@/api/admin/hooks/secrets";
import { Sheet } from "@/components/ui/sheet";
import { Loaded } from "@/pages/connections/parts";
import { ChangeDescription, ChangeDestinations, ChangeWho } from "./ChangeSheets";
import { DeleteSecrets } from "./DeleteSecrets";
import { EnterValue } from "./EnterValue";

export type Change = "value" | "destinations" | "who" | "description";

const SHEETS: Record<Change, (props: { s: SecretDetails; onClose: () => void }) => React.ReactNode> = { value: EnterValue, destinations: ChangeDestinations, who: ChangeWho, description: ChangeDescription };

/** Changes one part of a secret. What uses it is read first, so that the window can say what the change does. */
export function ChangeSecret({ name, change, onClose }: { name: string; change: Change; onClose: () => void }) {
  const from = useSecretDetails(name);
  const Which = SHEETS[change];
  if (from.data) return <Which s={from.data} onClose={onClose} />;
  return <Sheet open title={name} onClose={onClose} dirty={false}><Loaded from={from} what="This secret">{() => null}</Loaded></Sheet>;
}

/** Deletes one secret from the list, after naming what stops. */
export function DeleteFromList({ rows, onClose, onDone }: { rows: SecretRow[]; onClose: () => void; onDone: (names: string[]) => void }) {
  const [one] = rows;
  const { data } = useSecretDetails(one!.name, rows.length === 1 && one!.state !== "not_stored" && !one!.application);
  return <DeleteSecrets rows={rows} uses={data?.uses} onClose={onClose} onDone={onDone} />;
}
