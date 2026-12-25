import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { IdCard } from "lucide-react";

import { refusedField, toastWithUndo } from "@/api/changes";
import { useSharePersonas } from "@/api/portal/hooks";
import { againPrompts, offerPrompt, takeOfferBack, useChangePrompt } from "@/api/prompts/prompts";
import type { PromptDetail } from "@/api/prompts/types";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import type { PickSource } from "@/lib/picker";

type Scope = "global" | "persona";
const WHO: { value: Scope; label: string }[] = [{ value: "global", label: "Everyone" }, { value: "persona", label: "People with a certain persona" }];

function usePersonas(): PickSource {
  const { data, isPending, isError, refetch } = useSharePersonas();
  return { word: ["persona", "personas"], placeholder: "Search personas", items: data?.personas.map((p) => ({ id: p.name, name: p.display_name || p.name, icon: IdCard })), loading: isPending, failed: isError, onRetry: () => void refetch() };
}

/** Asks an administrator to give the prompt to others. */
export function OfferSheet({ prompt, onClose }: { prompt: PromptDetail; onClose: () => void }) {
  const [scope, setScope] = useState<Scope>("global");
  const [personas, setPersonas] = useState<string[]>([]);
  const [message, setMessage] = useState("");
  const source = usePersonas();
  const qc = useQueryClient();
  const offer = useChangePrompt(() => offerPrompt(prompt.id, { scope, personas: scope === "persona" ? personas : [], message: message.trim() }));
  const field = refusedField(offer.error);
  const refused = (name: string) => (field === name ? offer.error?.message : undefined);
  const change = <V,>(set: (value: V) => void) => (value: V) => {
    set(value);
    if (offer.isError) offer.reset();
  };
  const send = () => offer.mutate(undefined, {
    onSuccess: () => {
      toastWithUndo("Your request is sent. The answer arrives in your Inbox.", () => takeOfferBack(prompt.id), () => void againPrompts(qc), "The request is taken back");
      onClose();
    },
  });
  const known = field === "scope" || field === "personas" || field === "message";
  return (
    <Sheet
      open
      kind="small"
      title="Offer it to others"
      about="An administrator reads your request and decides."
      onClose={onClose}
      dirty={message.trim() !== "" || personas.length > 0}
      busy={offer.isPending}
      onSubmit={send}
      failure={offer.error && !known && `The request was not sent: ${offer.error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={offer.isPending && "Sending…"}>Send the request</Button></>}
    >
      <RadioField label="Who should get it?" value={scope} onChange={change(setScope)} options={WHO} error={refused("scope")} />
      {scope === "persona" && <PickManyField label="Personas" required missing="Choose at least one persona." source={source} value={personas} onChange={change(setPersonas)} error={refused("personas")} />}
      <TextAreaField label="Message" rows={3} max={1000} help="What the prompt is good for, and what you tested." value={message} onChange={change(setMessage)} error={refused("message")} />
    </Sheet>
  );
}
