import { FilesFact, FollowingFact } from "@/components/discussion/PageFacts";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import type { Navigate } from "../../words";
import { Fact } from "./ThingHead";

/** What the discussion of a work item or an epic adds to its facts: its files, and who follows it. */
export function TalkFacts({ id, closed, onNavigate }: { id: string; closed?: boolean; onNavigate: Navigate }) {
  const { feedback } = usePortalAccess();
  if (!feedback) return null;
  return <><FilesFact page={id} fact={Fact} onNavigate={onNavigate} /><FollowingFact page={id} fact={Fact} closed={closed} /></>;
}
