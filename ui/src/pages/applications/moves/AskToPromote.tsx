import { useState } from "react";

import { useAskToPromote, useMovePreview, type Move } from "@/api/applications/moves";
import { newerVersion } from "@/api/changes";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { toast } from "@/lib/toast";
import type { AppPage } from "../page/asks";
import { Buttons, refusal } from "../work/buttons";
import { NotYet } from "../work/WorkSheet";
import { PromotionChanges } from "./PromotionChanges";

interface Props extends AppPage {
  /** The environment whose release goes on to the next one. */
  from: string;
  onClose: () => void;
}

/** The owner asks an administrator for a promotion (#3753). */
export function AskToPromote({ id, detail, from, onClose }: Props) {
  const list = detail.application.environments;
  const to = list[list.findIndex((e) => e.name === from) + 1]?.name ?? "";
  const { data, isError, refetch } = useMovePreview(id, from, "promote", { on: to !== "" });
  if (!data) return <NotYet title={`Ask to promote to ${to}`} what={`What would change in ${to}`} still="Nothing was requested." failed={isError} onRetry={() => void refetch()} onClose={onClose} />;
  return <Asked id={id} from={from} move={data} onAgain={() => void refetch()} onClose={onClose} />;
}

function Asked({ id, from, move, onAgain, onClose }: { id: string; from: string; move: Move; onAgain: () => void; onClose: () => void }) {
  const { environment: to, release, running } = move;
  const [reason, setReason] = useState("");
  const ask = useAskToPromote(id, from);
  const send = () => ask.mutate({ release, reason: reason.trim() }, {
    onSuccess: ({ waiting }) => { onClose(); toast({ text: waiting ? "Approval requested" : `${to} runs release ${release}` }); },
    // Another release came meanwhile: the question is about that one from now on.
    onError: (e) => { if (newerVersion(e)) onAgain(); },
  });
  return (
    <Sheet
      open
      title={`Ask to promote release ${release} to ${to}?`}
      about={running ? `${to} runs release ${running} now` : `${to} has no release yet`}
      onClose={onClose}
      dirty={reason !== ""}
      busy={ask.isPending}
      onSubmit={send}
      failure={refusal("Nothing was requested.", ask.error)}
      footer={<Buttons onClose={onClose} act="Request approval" busy={ask.isPending} doing="Sending the request…" again={ask.isError} />}
    >
      <PromotionChanges move={move} />
      <Note tone="info" title="Approval required">An administrator approves the promotion. Until then, {to} {running ? `keeps release ${running}` : "stays empty"}.</Note>
      <TextAreaField label="Reason" max={2000} help="Shown to the administrator who reviews the request." value={reason} onChange={setReason} />
    </Sheet>
  );
}
