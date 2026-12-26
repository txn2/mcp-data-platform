import { useIsMutating } from "@tanstack/react-query";

import { useLookForKnowledge, type KnowledgeCheckResult } from "@/api/admin/hooks/apiKnowledge";
import { toast } from "@/lib/toast";

function sayFound({ result, error }: KnowledgeCheckResult): string {
  switch (result) {
    case "applied": return "An update was found and applied.";
    case "held": return "An update is available for review.";
    case "failed": return `The check failed: ${error ?? "the URL did not return a valid file."} Nothing was changed.`;
    case "untrusted": return "The file was not read, because no connection of this catalog is trusted.";
    default: return "No updates";
  }
}

/** Reads the file of the vendor now, and says what was found. Every button of the page shows that it runs. */
export function useKnowledgeLook(catalog: string) {
  const look = useLookForKnowledge(catalog);
  const running = useIsMutating({ mutationKey: ["api-catalogs", "one", catalog, "knowledge", "look"] }) > 0;
  return {
    looking: running,
    start: () => look.mutate(undefined, {
      onSuccess: (found) => toast({ text: sayFound(found) }),
      onError: (e) => toast({ text: `The check failed: ${e.message}. Nothing was changed.` }),
    }),
  };
}
