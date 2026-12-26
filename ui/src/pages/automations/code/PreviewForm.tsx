import { Eye } from "lucide-react";
import { useMutation } from "@tanstack/react-query";

import { previewForm } from "@/api/automations/code";
import { BarButton } from "@/components/ui/code-bar";
import { toast } from "@/lib/toast";
import { whyNot } from "../words";

/** Shows the form of this code on a page of its own. */
export function PreviewForm({ id, text }: { id: string; text: string }) {
  const work = useMutation({
    mutationFn: () => previewForm(id, text),
    onSuccess: ({ url }) => {
      const open = () => window.open(url, "_blank", "noopener,noreferrer");
      open();
      toast({ text: "The form opens in a new tab. Nothing that you send in it is saved.", open: { label: "Open it again", run: open } });
    },
    onError: (error) => toast({ text: `The form cannot be shown. ${whyNot(error)}` }),
  });
  return <BarButton disabled={work.isPending} onClick={() => work.mutate()}><Eye aria-hidden />Preview<span className="max-md:hidden">the form</span></BarButton>;
}
