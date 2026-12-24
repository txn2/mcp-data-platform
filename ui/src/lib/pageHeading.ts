import { createContext, useContext, useLayoutEffect } from "react";

/**
 * How a page tells the frame around it that it draws its own heading, so the
 * frame does not draw a second one (#3290). Outside the portal's frame there
 * is nobody to tell, and the call does nothing.
 */
export const OwnHeading = createContext<(drawn: boolean) => void>(() => {});

/** Called by a page, or a shared part, that draws the page's h1 itself. */
export function useOwnHeading() {
  const tell = useContext(OwnHeading);
  useLayoutEffect(() => {
    tell(true);
    return () => tell(false);
  }, [tell]);
}
