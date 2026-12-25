import { useIsMutating } from "@tanstack/react-query";

import { useLookForKnowledge, type KnowledgeCheckResult } from "@/api/admin/hooks/apiKnowledge";
import { toast } from "@/lib/toast";

function sayFound({ result, error }: KnowledgeCheckResult): string {
  switch (result) {
    case "applied": return "There was an update. It is in use now.";
    case "held": return "There is an update. Decide whether to use it.";
    case "failed": return `The look failed: ${error ?? "the address did not answer as expected."} Nothing was changed.`;
    case "untrusted": return "Nothing was read. No connection of this catalog is trusted.";
    default: return "There is nothing new";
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
      onError: (e) => toast({ text: `The look failed: ${e.message}. Nothing was changed.` }),
    }),
  };
}
