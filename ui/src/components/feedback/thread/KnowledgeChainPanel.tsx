import { useThreadChain } from "@/api/portal/hooks";
import { Note } from "@/components/ui/say";
import { placeOfAddress } from "../meta";

/** What became of a thread that was sent to Knowledge (#602): waiting, or part of it, and where. */
export function KnowledgeChainPanel({ threadId }: { threadId: string }) {
  const { data: chain } = useThreadChain(threadId, true);
  const applied = chain?.changesets.filter((c) => !c.rolled_back) ?? [];
  if (applied.length > 0) {
    const places = [...new Set(applied.map((c) => placeOfAddress(c.target_urn)))];
    return <Note title="Now part of Knowledge.">It was added to {places.join(", ")}.</Note>;
  }
  if (chain && chain.changesets.length > 0) return <Note tone="warn" title="No longer part of Knowledge.">It was added, and later taken out again.</Note>;
  return <Note title="Sent to Knowledge.">A reviewer will check it before assistants use it. You will see the answer here.</Note>;
}
