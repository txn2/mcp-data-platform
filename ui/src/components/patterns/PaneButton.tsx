import { createContext, useContext, useLayoutEffect } from "react";
import { PanelLeft } from "lucide-react";

import { Button } from "@/components/ui/button";

/** The side pane of this section, while it is closed. */
export interface ClosedPane {
  label: string;
  onOpen: () => void;
  /** Says that the button is drawn by the page, in the row of its title. */
  claim: () => () => void;
}

/** Given by the frame around the page. Undefined where the section has no pane, or it is open. */
export const ClosedPaneContext = createContext<ClosedPane | undefined>(undefined);

/** Opens the side pane of the section. It stands in the row of the page's title. The frame's own one, for a page without such a row, claims nothing. */
export function PaneButton({ claims = true }: { claims?: boolean }) {
  const pane = useContext(ClosedPaneContext);
  const claim = claims ? pane?.claim : undefined;
  useLayoutEffect(() => claim?.(), [claim]);
  if (!pane) return null;
  return <Button type="button" variant="outline" className="max-md:hidden" onClick={pane.onOpen}><PanelLeft aria-hidden />{pane.label}</Button>;
}
