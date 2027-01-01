import { waitFor } from "@testing-library/react";
import type { HttpHandler } from "msw";

import { useOutbox } from "@/api/portal/hooks/chatTalk";
import { outbox } from "@/lib/chat/outbox";
import { resetChats } from "@/mocks/data/chatStore";
import { chatHandlers } from "@/mocks/handlers/chats";
import { projectTopicHandlers } from "@/mocks/handlers/projectTopics";
import { ChatPage } from "@/pages/chat/ChatPage";
import { endProjects, serveProjects } from "./projects";
import { renderAt, type SentRequest } from "./serve";

/** Answers from the chats of the mock portal, in one of its states: "one", "many", "refused". */
export function serveChats(state = "", ...first: HttpHandler[]): SentRequest[] {
  localStorage.setItem("mock-chats", state);
  resetChats();
  return serveProjects(...first, ...chatHandlers, ...projectTopicHandlers);
}

function Shown(props: Parameters<typeof ChatPage>[0]) {
  // The frame of the portal sends what waits, whatever page is open.
  useOutbox();
  return <ChatPage {...props} />;
}

/** Shows an address of the chats, such as "/chat/prj_web". */
export const showChats = (address: string) => renderAt(address, ({ currentPath, onNavigate }) => <Shown route={currentPath.split(/[?#]/)[0]!} currentPath={currentPath} onNavigate={onNavigate} />);

export function endChats() {
  for (const { key } of outbox.get()) outbox.drop(key);
  endProjects();
  localStorage.clear();
}

/** The message with this text in it. The list has some of the same words. */
export const message = (text: string) =>
  waitFor(() => {
    const found = [...document.querySelectorAll<HTMLElement>("article")].find((a) => a.textContent.includes(text));
    if (!found) throw new Error(`no message with “${text}”`);
    return found;
  });
/** What was sent to a chat, such as ("POST", "/messages"). */
export const sentTo = (sent: SentRequest[], method: string, rest: string) => sent.filter((r) => r.method === method && r.path.startsWith("/api/v1/portal/chats") && r.path.split("?")[0]!.endsWith(rest));
