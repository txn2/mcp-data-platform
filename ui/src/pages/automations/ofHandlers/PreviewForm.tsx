import { useMutation } from "@tanstack/react-query";
import { Eye } from "lucide-react";

import { previewSaved } from "@/api/automations/approval";
import { Button } from "@/components/ui/button";
import { toast } from "@/lib/toast";
import type { One } from "../page/useOne";
import { whyNot } from "../words";

/** Opens the saved version of the form, for the reader alone. */
export function PreviewForm({ one, label = "Preview" }: { one: One; label?: string }) {
  const work = useMutation({ mutationFn: () => previewSaved(one.id) });
  const open = () => work.mutate(undefined, {
    onSuccess: ({ url }) => {
      const show = () => window.open(url, "_blank", "noopener,noreferrer");
      show();
      toast({ text: "The preview is open in a new tab. Nothing that you send there is saved.", open: { label: "Open it again", run: show } });
    },
    onError: (err) => toast({ text: `The preview could not be opened. ${whyNot(err)}` }),
  });
  return <Button type="button" variant="outline" busy={work.isPending && "Opening…"} onClick={open}><Eye aria-hidden />{label}</Button>;
}
