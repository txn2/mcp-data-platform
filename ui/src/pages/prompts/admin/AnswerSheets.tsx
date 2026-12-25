import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { refusedField, toastWithUndo } from "@/api/changes";
import { useName } from "@/api/portal/hooks/names";
import { againPrompts, changePrompt, useChangePrompt, useNameFree } from "@/api/prompts/prompts";
import type { PromptDetail } from "@/api/prompts/types";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { useDebounced } from "@/lib/useDebounced";
import { codeFrom } from "../edit/draft";
import { subject, titleOf } from "../parts/words";
import type { Deciding } from "./useDeciding";

/** Asks why, which the person who asked reads. The reason is kept outside, for when a newer text has to be read first. */
export function RefuseSheet({ prompt, reason, onReason, deciding, onClose }: { prompt: PromptDetail; reason: string; onReason: (reason: string) => void; deciding: Deciding; onClose: () => void }) {
  const [failed, setFailed] = useState("");
  const asker = prompt.request?.asked_by;
  const name = useName(asker) ?? asker;
  const gone = prompt.owner_left && asker === prompt.owner;
  const send = () => {
    setFailed("");
    deciding.refuse(prompt, reason.trim()).then(onClose, (e: Error) => setFailed(e.message));
  };
  return (
    <Sheet
      open
      kind="small"
      title="Refuse the request"
      about={subject([prompt])}
      onClose={onClose}
      dirty={reason.trim() !== ""}
      busy={deciding.busy}
      onSubmit={send}
      failure={failed && `It was not refused: ${failed}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={deciding.busy && "Sending…"}>Refuse it</Button></>}
    >
      <TextAreaField label="Reason" required missing="Write a reason." rows={4} max={500} help={gone ? "It stands on the page of the prompt." : `${name} reads this in the Inbox. It also stands on the page of the prompt.`} value={reason} onChange={onReason} />
    </Sheet>
  );
}

const TAKEN = "There is a prompt of the library with this name.";

/** Gives a prompt another name, where the library has one with this name. */
export function ChangeNameSheet({ prompt, onClose }: { prompt: PromptDetail; onClose: () => void }) {
  const [title, setTitle] = useState(titleOf(prompt));
  const qc = useQueryClient();
  const code = codeFrom(title);
  const free = useNameFree({ name: useDebounced(code, 250), id: prompt.id, admin: true, scope: "global" }).data;
  const save = useChangePrompt(() => changePrompt(prompt.id, { display_name: title.trim(), name: code }, prompt.base_version, true));
  const refused = refusedField(save.error) ? save.error?.message : undefined;
  const check = () => {
    if (!code) return "Use at least one letter or number.";
    return free?.available === false ? (free.reason ?? TAKEN) : "";
  };
  const submit = () => save.mutate(undefined, {
    onSuccess: (now) => {
      toastWithUndo("The name is changed", () => changePrompt(prompt.id, { display_name: prompt.display_name, name: prompt.name }, now.base_version, true), () => void againPrompts(qc));
      onClose();
    },
  });
  return (
    <Sheet
      open
      kind="small"
      title="Change the name"
      about={subject([prompt])}
      onClose={onClose}
      dirty={title !== titleOf(prompt)}
      busy={save.isPending}
      onSubmit={submit}
      failure={save.error && !refused && `The name was not changed: ${save.error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={save.isPending && "Saving…"}>Save</Button></>}
    >
      <TextField label="Name" required missing="Type a name." max={200} help="The name for assistants is made from it. Chats and notes that use the old name no longer find the prompt." value={title} onChange={(text) => { setTitle(text); save.reset(); }} check={check} error={refused} />
    </Sheet>
  );
}
