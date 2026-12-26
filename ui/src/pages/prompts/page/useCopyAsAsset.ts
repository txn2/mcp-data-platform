import { useState } from "react";

import { useCreateAsset } from "@/api/portal/hooks";
import type { PromptDetail } from "@/api/prompts/types";
import { toast } from "@/lib/toast";
import { titleOf } from "../parts/words";

/** Keeps the text as an asset, which stays as it is when the prompt changes. */
export function useCopyAsAsset(p: PromptDetail) {
  const create = useCreateAsset();
  const [saved, setSaved] = useState("");
  const save = () => create.mutate(
    { name: titleOf(p), description: p.description || `The text of the prompt “${titleOf(p)}”`, content_type: "text/markdown", content: p.content, tags: p.category ? ["prompt", p.category] : ["prompt"] },
    { onSuccess: (asset) => setSaved(asset.id), onError: (e) => toast({ text: `The copy could not be saved: ${e.message}` }) },
  );
  return { saved, save };
}
