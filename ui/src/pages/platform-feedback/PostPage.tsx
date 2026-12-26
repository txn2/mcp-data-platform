import { useMemo, useState } from "react";
import { Link } from "lucide-react";

import { usePost, type PostKind, type PostPage as Post } from "@/api/admin/hooks/platformFeedback";
import type { ListPlace } from "@/api/list";
import { ActionMenu } from "@/components/ui/action-menu";
import { StepButtons, type Neighbors } from "@/components/ui/list-sheet";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { fromAddress, toAddress, type ListState } from "@/lib/list";
import { plural } from "@/lib/values";
import { loadOf, ThingPage } from "@/pages/knowledge/parts/ThingPage";
import { useMarking } from "./marking";
import { Decision } from "./post/Decision";
import { Reports } from "./post/Reports";
import { Says } from "./post/Says";
import { Sent } from "./post/Sent";
import { BASE, EVERY, headingOf, LISTS, plain, postPath, sayStatus, STATUS, type Go } from "./words";

/** The list that the address names, as the server takes it. A link to the post alone names none. */
function listOf(path: string): { state: ListState; asked: ListState; kind?: PostKind } {
  const state = fromAddress(path.split("?")[1] ?? "");
  const kind = state.filters.kind?.[0];
  if (kind !== "blocked" && kind !== "improvement") return { state, asked: state };
  const st = state.filters.st?.filter((s) => s !== EVERY) ?? [];
  return { state, asked: { ...state, filters: { ...state.filters, st } }, kind };
}

/** The way on in the list. A post that was decided has left it, so its place is the one it had. */
function stepsOf(place: ListPlace | undefined, onStep: (id: string) => void): Neighbors | undefined {
  if (!place || place.position === 0) return undefined;
  return {
    at: place.position - 1,
    total: place.total,
    onStep: (by) => {
      const to = by === 1 ? place.next : place.previous;
      if (to) onStep(to);
    },
  };
}

function Line({ post }: { post: Post }) {
  return (
    <span className="flex flex-wrap items-baseline gap-x-3">
      <Status word={sayStatus(post)} tone={STATUS[post.status].tone} />
      <span>{plural(post.report_count, "report")}. Last report: <When at={post.last_reported_at} /></span>
    </span>
  );
}

type Asked = ReturnType<typeof listOf>;

/** Which way this page goes back, and on to the next post. The post is not known at first, and its kind is then the list's. */
function useWays({ state, kind }: Asked, post: Post | undefined, had: ListPlace | undefined, onNavigate: Go) {
  const { name, path } = LISTS[post?.kind ?? kind ?? "blocked"];
  const place = post?.place.position ? post.place : had;
  return {
    up: { label: name, onOpen: () => onNavigate(kind ? `${path}${toAddress(plain(state))}` : path) },
    steps: kind && stepsOf(place, (to) => onNavigate(postPath(to, kind, state), { replace: true })),
  };
}

function Actions({ id, steps }: { id: string; steps?: Neighbors }) {
  return (
    <>
      {steps && <StepButtons steps={steps} />}
      <ActionMenu label="More actions" groups={[[{ id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(`${BASE}/${encodeURIComponent(id)}`)) }]]} />
    </>
  );
}

/** One post: what an agent reported, who else did, and what is done about it (#3501). */
export function PostPage({ id, currentPath, onNavigate }: { id: string; currentPath: string; onNavigate: Go }) {
  const list = useMemo(() => listOf(currentPath), [currentPath]);
  const { data: post, error, refetch } = usePost(id, list.asked);
  const [had, setHad] = useState<ListPlace>();
  const marking = useMarking({ before: () => { if (post?.place.position) setHad(post.place); } });
  const { up, steps } = useWays(list, post, had, onNavigate);
  const shown = post && {
    name: headingOf(post),
    line: <Line post={post} />,
    actions: <Actions id={id} steps={steps} />,
    first: <Says post={post} go={onNavigate} />,
    top: <Decision post={post} actions={marking.actionsFor([post])} busy={marking.busy} go={onNavigate} />,
    main: <Reports post={post} go={onNavigate} />,
    side: <Sent post={post} go={onNavigate} />,
  };
  return (
    <>
      <ThingPage
        up={up}
        word="post"
        name=""
        load={loadOf(post !== undefined, error)}
        onAgain={() => void refetch()}
        gone={{ text: "The link is incorrect, or the post belongs to another portal.", go: "View all posts" }}
        {...shown}
      />
      {marking.sheet}
    </>
  );
}
