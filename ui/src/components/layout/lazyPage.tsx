import { createElement, lazy, Suspense, useState, type ComponentType, type ReactNode } from "react";
import { PageLoading } from "./PageStates";

type Fetch = () => Promise<unknown>;

/** The pages whose code is not here yet, in the order they were declared. */
const waiting: Record<"everyone" | "admin", Set<Fetch>> = { everyone: new Set(), admin: new Set() };

/**
 * A page whose code is fetched when it is opened, or before that by
 * `fetchPagesAhead`. It waits for its code by itself: under one boundary for
 * all pages, React keeps the page before it, hidden and with its heading,
 * until the code of the next one is here. A page whose code is here is drawn
 * at once, without the loading state between.
 */
export function lazyPage<C extends (props: never) => ReactNode>(load: () => Promise<{ default: C }>, readers: "everyone" | "admin" = "everyone", Waiting: ComponentType = PageLoading) {
  type Props = Parameters<C>[0];
  type Page = ComponentType<Props>;
  let here: Page | undefined;
  const get = () => load().then((m) => {
    here = m.default as unknown as Page;
    waiting[readers].delete(get);
    return { default: here };
  });
  const Later = lazy(get) as unknown as Page;
  waiting[readers].add(get);
  return function LazyPage(props: Props) {
    // Kept while the page is open: another type would start it again.
    const [Shown] = useState<{ page: Page }>(() => ({ page: here ?? Later }));
    return <Suspense fallback={<Waiting />}>{createElement(Shown.page, props)}</Suspense>;
  };
}

/** The same for the pages of administration, which only administrators fetch ahead. */
export const lazyAdminPage = <C extends (props: never) => ReactNode>(load: () => Promise<{ default: C }>, Waiting?: ComponentType) => lazyPage(load, "admin", Waiting);

const whenIdle = (then: () => void) => (typeof requestIdleCallback === "function" ? requestIdleCallback(then, { timeout: 3_000 }) : setTimeout(then, 300));

/**
 * Fetches the code of the pages that were not opened yet, one after another
 * while the browser has nothing else to do, so that opening one does not wait
 * for it. Not on a connection where the reader asked to save data.
 */
export function fetchPagesAhead(isAdmin: boolean): () => void {
  let stopped = (navigator as { connection?: { saveData?: boolean } }).connection?.saveData === true;
  const tried = new Set<Fetch>();
  const next = () => {
    if (stopped) return;
    // Read each time: the code of one page can declare others.
    const get = [...waiting.everyone, ...(isAdmin ? waiting.admin : [])].find((g) => !tried.has(g));
    if (!get) return;
    tried.add(get);
    // One that does not arrive is asked for again when it is opened.
    get().catch(() => undefined).finally(() => whenIdle(next));
  };
  whenIdle(next);
  return () => { stopped = true; };
}
