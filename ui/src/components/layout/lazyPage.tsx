import { createElement, lazy, Suspense, type ComponentType, type ReactNode } from "react";
import { PageLoading } from "./PageStates";

/**
 * A page whose code is fetched when it is opened. It waits for that by itself:
 * under one boundary for all pages, React keeps the page before it, hidden and
 * with its heading, until the code of the next one is here.
 */
export function lazyPage<C extends (props: never) => ReactNode>(load: () => Promise<{ default: C }>) {
  type Props = Parameters<C>[0];
  const Page = lazy(load as unknown as () => Promise<{ default: ComponentType<Props> }>) as unknown as ComponentType<Props>;
  return function LazyPage(props: Props) {
    return <Suspense fallback={<PageLoading />}>{createElement(Page, props)}</Suspense>;
  };
}
