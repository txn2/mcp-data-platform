import * as React from "react";
import { ArrowLeft } from "lucide-react";

import { useOperation, useOperations, type Operation, type OperationRef, type OperationSource } from "@/api/apis/operations";
import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { useDebounced } from "@/lib/useDebounced";
import { cn } from "@/lib/utils";
import { groupOf, isSame, OperationList } from "./OperationList";
import { OperationPage, type OperationPageProps } from "./OperationPage";
import type { OperationsAddress } from "./useOperationsAddress";

interface ViewProps extends Pick<OperationPageProps, "use" | "vendor" | "about" | "instead" | "gone" | "usedBy" | "showsSaved" | "showsPart" | "onNavigate"> {
  source: OperationSource;
  at: OperationsAddress;
  /** Chosen, when no operation is. */
  start: React.ReactNode;
  /** On a phone the start takes the place of the list. */
  phoneStart?: boolean;
  /** The start is a card at the side of the list, and above it on a phone. The list has the room until an operation is chosen. */
  startAside?: boolean;
  example: string;
  headings?: Record<string, string>;
  /** Before the search, in the list. */
  lead?: React.ReactNode;
}

const columnsOf = (starts: boolean, aside?: boolean) => (starts && aside ? "lg:grid-cols-[minmax(0,2fr)_minmax(17.5rem,1fr)]" : "lg:grid-cols-[minmax(17rem,22rem)_minmax(0,1fr)]");

const focusOn = (find: () => HTMLElement | null | undefined) => requestAnimationFrame(() => find()?.focus());

/** On a phone the list and the operation take each other's place, and the cursor goes with them. */
function useCursor(op?: string) {
  const root = React.useRef<HTMLDivElement>(null);
  const last = React.useRef(op);
  React.useEffect(() => {
    const before = last.current ?? "";
    last.current = op;
    if (before === (op ?? "") || window.matchMedia("(min-width: 1024px)").matches) return;
    window.scrollTo(0, 0);
    const one = (find: string) => root.current?.querySelector<HTMLElement>(find);
    focusOn(() => (op ? one("[data-back]") : one(`[data-operation="${CSS.escape(before)}"]`) ?? one("#operations")));
  }, [op]);
  return root;
}

/** The open one. A long list may come without it, but its own page knows its topic. */
function useOpened(source: OperationSource, op: OperationRef | null, listed: Operation[] = []): Operation | undefined {
  const { data } = useOperation(source, op);
  return listed.find((o) => isSame(op, o)) ?? data;
}

/**
 * The operations on the left and the chosen one on the right. On a phone they
 * are two pages, with the way back above the operation.
 */
export function OperationsView({ source, at, start, phoneStart = false, startAside, example, headings, lead, ...page }: ViewProps) {
  const { look, onLook, op, hrefOf, onOpen } = at;
  const q = useDebounced(look.q, 250);
  const { data, isError, isPlaceholderData, refetch } = useOperations(source, { ...look, q });
  const root = useCursor(op?.id);
  const opened = useOpened(source, op, data?.items);
  return (
    <div ref={root} className={cn("grid grid-cols-[minmax(0,1fr)] items-start gap-3", columnsOf(!op, startAside))}>
      {startAside && !op && <div className="min-w-0 lg:order-last">{start}</div>}
      <div className={cn("min-w-0 lg:sticky lg:top-3", (op || phoneStart) && "max-lg:hidden")}>
        <OperationList
          source={source} page={data} failed={isError} waits={isPlaceholderData || q !== look.q} onAgain={() => void refetch()}
          look={look} onLook={onLook} current={op} currentGroup={opened && groupOf(opened)}
          example={example} headings={headings} start={lead} hrefOf={hrefOf} onOpen={onOpen}
        />
      </div>
      <Beside {...page} source={source} op={op} at={at} start={start} phoneStart={phoneStart} startAside={startAside} />
    </div>
  );
}

/** What stands beside the list: the chosen operation, or the start where that has no place of its own. */
function Beside({ op, start, phoneStart, startAside, ...page }: Omit<ChosenProps, "op"> & Pick<ViewProps, "start" | "phoneStart" | "startAside"> & { op: OperationRef | null }) {
  if (op) return <Chosen {...page} op={op} />;
  return !startAside && <div className={cn("min-w-0", !phoneStart && "max-lg:hidden")}>{start}</div>;
}

type ChosenProps = Omit<OperationPageProps, "href" | "onAll"> & Pick<ViewProps, "at">;

/** The chosen operation, with the way back to the list on a phone. */
function Chosen({ op, at, ...page }: ChosenProps) {
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2">
      <div className="lg:hidden"><Button asChild variant="link" className="px-0"><a data-back href={at.listHref} onClick={openHere(() => at.onAll())}><ArrowLeft aria-hidden />Operations</a></Button></div>
      <OperationPage key={`${op.spec}|${op.id}`} {...page} op={op} href={at.hrefOf(op)} onAll={() => at.onAll(true)} />
    </div>
  );
}
