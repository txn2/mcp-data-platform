import { CircleCheck, Lock, Pin } from "lucide-react";

import type { Topic } from "@/api/portal/hooks/projectTopics";
import { Badge } from "@/components/ui/badge";

/** How a topic stands, in words beside its title. */
export function TopicMarks({ topic: t }: { topic: Pick<Topic, "new" | "pinned" | "answered" | "closed"> }) {
  return (
    <>
      {t.new && <Badge>New</Badge>}
      {t.answered && <Badge variant="success"><CircleCheck aria-hidden />Answered</Badge>}
      {t.pinned && <Badge variant="muted"><Pin aria-hidden />Pinned</Badge>}
      {t.closed && <Badge variant="muted"><Lock aria-hidden />Closed</Badge>}
    </>
  );
}

export const TopicTag = ({ children }: { children: React.ReactNode }) => <Badge variant="secondary" className="shrink"><span className="truncate">{children}</span></Badge>;
