import { useState } from "react";

import { useStartChat } from "@/api/portal/hooks/chats";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { DialogClose } from "@/components/ui/dialog";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { whyNot } from "@/lib/discussion";
import { usePeopleSource } from "@/lib/pickerPeople";
import { useAuthStore } from "@/stores/auth";

/** As many as one chat between people holds, without the one who starts it. */
const MOST = 7;

/** Chooses who to write to. The same people always have the same chat. */
export function NewMessage({ to, onClose, onStarted }: { /** Somebody who is chosen already. */ to?: string; onClose: () => void; onStarted: (chat: string) => void }) {
  const [people, setPeople] = useState<string[]>(to ? [to.toLowerCase()] : []);
  const me = useAuthStore((s) => s.user?.email ?? "").toLowerCase();
  const name = useName(to);
  const all = usePeopleSource({ placeholder: "Name or address" }, { confirmedOnly: true });
  const source = { ...all, items: all.items?.filter((i) => i.id !== me) };
  const start = useStartChat();
  return (
    <Sheet
      open
      kind="small"
      title="New message"
      dirty={false}
      busy={start.isPending}
      onClose={onClose}
      onSubmit={() => start.mutate(people, { onSuccess: (c) => onStarted(c.id) })}
      failure={start.isError && <Note tone="error" title="The chat could not be opened">{whyNot(start.error)}</Note>}
      footer={<><DialogClose asChild><Button type="button" variant="outline" disabled={start.isPending}>Cancel</Button></DialogClose><Button type="submit" busy={start.isPending && "Opening…"}>Write a message</Button></>}
    >
      <PickManyField label="To" required missing="Choose who to write to." help={`One person, or up to ${MOST}. For more, use the channel of a project.`} max={MOST} source={source} known={to ? [{ id: to.toLowerCase(), name: name ?? to, email: to }] : undefined} refuse={(i) => (i.mark === "External" ? "People from outside the organization have no chat." : "")} value={people} onChange={setPeople} />
    </Sheet>
  );
}
