import type { TopicShow } from "@/api/portal/hooks/projectTopics";
import { topicPath } from "@/lib/discussion";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { toProject } from "../words";

// What the pages of the Discussions say in the same words, and their addresses (#3597).

export const toTopics = (project: string, rest = "") => toProject(project, `/discussions${rest}`);
export const toTopic = topicPath;
/** The topics that have a tag. */
export const toTagged = (project: string, tag: string) => toTopics(project, `?${new URLSearchParams({ "f.tag": tag })}`);

/** What can be shown. A list is open topics until something else is chosen. */
export const SHOWS: { value: TopicShow; text: string; label: string }[] = [
  { value: "open", text: "Open", label: "Topics that are open" },
  { value: "new", text: "New to you", label: "Topics with something you have not read" },
  { value: "mine", text: "Yours", label: "Topics you started" },
  { value: "closed", text: "Closed", label: "Topics that are closed" },
];

export const showOf = (state: ListState): TopicShow => SHOWS.find((s) => s.value === state.filters["show"]?.[0])?.value ?? "open";
export const tagOf = (state: ListState): string => state.filters["tag"]?.[0] ?? "";

/** The list with another choice, from its first page. "" takes one away. */
export function choose(state: ListState, filter: "show" | "tag", value: string): ListState {
  const { [filter]: _was, ...rest } = state.filters;
  return { ...state, page: 1, filters: value ? { ...rest, [filter]: [value] } : rest };
}

/** What the server is asked: the address leaves out that open topics are shown. */
export const askedFor = (state: ListState): ListState => choose(state, "show", showOf(state));
export const showOnly = (show: TopicShow): ListState => choose(EMPTY_LIST, "show", show === "open" ? "" : show);
