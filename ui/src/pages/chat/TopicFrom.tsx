import { useState } from "react";

import type { ChatMessage } from "@/api/portal/chatTypes";
import { useReadNames } from "@/api/portal/hooks/names";
import { plainText, quoteOf } from "@/lib/chat/words";
import { topicPath } from "@/lib/discussion";
import { refOfFile } from "@/lib/filePlace";
import { scanMentions } from "@/lib/mentions";
import { NewTopicSheet, type TopicStart } from "@/pages/projects/discussions/NewTopicSheet";
import type { Navigate } from "./address";

const LONGEST_TITLE = 120;

/** The first sentence, short enough for a title. */
function firstSentence(text: string): string {
  const [sentence = ""] = /^.+?[.?!](?=\s|$)/.exec(text) ?? [text];
  const said = sentence.replace(/[.]$/, "");
  return said.length <= LONGEST_TITLE ? said : `${said.slice(0, LONGEST_TITLE).replace(/\s+\S*$/, "")}…`;
}

/** A topic with the words of a message, and links to its files. */
export function topicOf(m: ChatMessage, names: Record<string, string>): TopicStart {
  const files = m.files.flatMap((f) => (f.resource ? [`[${f.name.replace(/[\\[\]]/g, "\\$&")}](${refOfFile(f.resource)})`] : []));
  return { from: m.id, title: firstSentence(plainText(m.text, names)), text: `${m.text ? quoteOf(m.text) : ""}${files.join("\n")}`.trimEnd() };
}

/** Which message a topic is made of, while its form is open. */
export function useTopicFrom() {
  const [made, setMade] = useState<TopicStart>();
  const names = useReadNames();
  return {
    made,
    start: (m: ChatMessage) => void names(scanMentions(m.text).map((n) => n.email)).then((known) => setMade(topicOf(m, known))),
    onClose: () => setMade(undefined),
  };
}

/** The form for a new topic, filled in from a message of the project's chat. */
export function TopicFrom({ project, made, onClose, onNavigate }: { project: string; made?: TopicStart; onClose: () => void; onNavigate: Navigate }) {
  if (!made) return null;
  return <NewTopicSheet project={project} start={made} onClose={onClose} onPosted={(id) => { onClose(); onNavigate(topicPath(project, id)); }} />;
}
