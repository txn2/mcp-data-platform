import type { ReactNode } from "react";

import type { ProjectHeader } from "@/api/portal/hooks/projectHeader";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { sayCount } from "@/lib/values";
import { toProjectChat } from "@/pages/chat/address";
import type { Navigate } from "../words";
import { toTopics } from "./topicWords";

type Kind = "chat" | "topics";

/** The two ways the people of a project talk (#3602): the chat, and topics. */
export function ChatOrTopics({ project, value, onNavigate, children }: { project: Pick<ProjectHeader, "id" | "topics">; value: Kind; onNavigate: Navigate; children?: ReactNode }) {
  const open = project.topics?.open;
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
      <SegmentedControl
        label="Chat or topics"
        value={value}
        onChange={(to) => onNavigate(to === "chat" ? toProjectChat(project.id) : toTopics(project.id))}
        options={[{ value: "chat", label: "The chat of this project", text: "Chat" }, { value: "topics", label: "Topics with a title, for later", text: open ? `Topics ${sayCount(open)}` : "Topics" }]}
      />
      <span className="flex-1 text-center text-muted-foreground max-md:hidden">Chat is for now. A topic is for a question that needs an answer later.</span>
      {children}
    </div>
  );
}
