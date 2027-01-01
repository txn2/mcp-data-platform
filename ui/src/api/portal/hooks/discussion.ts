import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "../client";
import type { EventFile, FeedbackTarget, ReactionKind } from "../types";
import { projectPath } from "./projectHeader";
import { refreshThreads } from "./threads";

// What a discussion has besides its messages (#3595, #3596): the files that are
// attached to it, who follows it, what a message said before, and reactions.

/** One file of an item's Files. */
export interface PageFile extends EventFile {
  /** The folder of the project's library it is in now. */
  path: string;
  added_by: string;
  added_at: string;
}

/** Where the discussion of a project's page is, with everything attached to it. */
export interface DiscussionPlace {
  files: PageFile[];
  project_id: string;
  /** Where its files are kept in the project's library. */
  folder: string;
  /** What the numbers of the project's work items start with: "OPS". */
  work_key: string;
  /** The reader may delete what others wrote here. */
  leads: boolean;
}

export interface Following {
  following: boolean;
  /** Addresses of everybody who is told of new comments. */
  people: string[];
}

/** What keeps the files of a discussion: its page, or the project where it is one of the project's topics (#3597). "" where a message takes none. */
export function placeOf(target: FeedbackTarget): string {
  if (target.type === "project") return `project:${target.id}`;
  return target.type === "knowledge_page" ? target.id : "";
}

function ofPage(part: string, page: string): string {
  const [, project] = /^project:(.+)$/.exec(page) ?? [];
  return `/threads/of-page/${part}?${new URLSearchParams(project ? { project_id: project } : { knowledge_page_id: page })}`;
}
const FOLLOWING = (page: string) => ["following", page];

export const readPlace = (page: string) => apiFetch<DiscussionPlace>(ofPage("files", page));

/**
 * The project's side of a discussion. Only a page of a project and a topic of
 * its Discussions have one: a discussion about anything else takes no files,
 * and answers 404.
 */
export function useDiscussionPlace(target: FeedbackTarget): DiscussionPlace | undefined {
  const page = placeOf(target);
  return useQuery({
    queryKey: ["threads", "place", page],
    queryFn: () => readPlace(page),
    enabled: page !== "",
    retry: false,
  }).data;
}

export const useFollowing = (page: string) => useQuery({ queryKey: FOLLOWING(page), queryFn: () => apiFetch<Following>(ofPage("following", page)), retry: false });

export function useFollow(page: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (following: boolean) => apiFetch<Following>(ofPage("following", page), { method: "PUT", body: JSON.stringify({ following }) }),
    onSuccess: (now) => qc.setQueryData(FOLLOWING(page), now),
  });
}

const message = (thread: string, event: string, part: string) => `/threads/${encodeURIComponent(thread)}/events/${encodeURIComponent(event)}/${part}`;

/** Gives the reader's reaction to a message, or takes it back. */
export function useReact() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ thread, event, reaction, on }: { thread: string; event: string; reaction: ReactionKind; on: boolean }) =>
      apiFetch(message(thread, event, "reaction"), { method: "PUT", body: JSON.stringify({ reaction, on }) }),
    onSuccess: () => refreshThreads(qc),
  });
}

/** What a message said before it was changed, the latest first. */
export function useRevisions(thread: string, event: string) {
  return useQuery({
    queryKey: ["threads", "revisions", thread, event],
    queryFn: () => apiFetch<{ revisions: { body: string; until: string }[] }>(message(thread, event, "revisions")).then((r) => r.revisions),
    retry: false,
  });
}

const OFFERED = 5;

/** The work items of a project to offer for what is typed after a #: by number or by words, those with the words in their title first. */
export function useWorkNamed(project: string | undefined, typed: string, on: boolean): { reference: string; title: string }[] {
  const { data } = useQuery({
    queryKey: ["work", project, "named", typed],
    queryFn: ({ signal }) => apiFetch<{ items: { reference: string; title: string }[] }>(`${projectPath(project!)}/work/list?${new URLSearchParams({ per_page: "30", ...(typed && { q: typed }) })}`, { signal }),
    enabled: on && Boolean(project),
    staleTime: 30_000,
    placeholderData: (was) => was,
    retry: false,
  });
  if (!on) return [];
  const words = typed.toLowerCase();
  const fits = (w: { reference: string; title: string }) => `${w.reference} ${w.title}`.toLowerCase().includes(words);
  const found = data?.items ?? [];
  return [...found.filter(fits), ...found.filter((w) => !fits(w))].slice(0, OFFERED).map(({ reference, title }) => ({ reference, title }));
}
