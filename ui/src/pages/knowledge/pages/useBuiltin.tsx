import { useState, type ReactNode } from "react";

import { restoreBuiltinPages, usePagesRefresh } from "@/api/portal/hooks/pages";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { plural } from "@/lib/values";
import { messageOf } from "../parts/sending";

type State = { is: "running" } | { is: "failed"; why: string } | { is: "done"; count: number } | null;

/** Brings back the built-in pages that were hidden, and says above the list what came of it. */
export function useBuiltin() {
  const [state, setState] = useState<State>(null);
  const refresh = usePagesRefresh();
  const run = async () => {
    setState({ is: "running" });
    try {
      const { restored } = await restoreBuiltinPages();
      await refresh();
      setState({ is: "done", count: restored });
    } catch (error) {
      setState({ is: "failed", why: messageOf(error) });
    }
  };
  const restore = () => void run();
  const hide = <Button type="button" variant="link" className="px-0" onClick={() => setState(null)}>Hide this</Button>;
  const note = (onShow: () => void): ReactNode => {
    if (!state) return null;
    if (state.is === "running") return <Note>The built-in pages are being brought back.</Note>;
    if (state.is === "failed") return <Note tone="warn" title="The built-in pages were not brought back.">{state.why} Nothing was changed. <Button type="button" variant="link" className="px-0" onClick={restore}>Try again</Button></Note>;
    if (state.count === 0) return <Note title="No built-in page is hidden.">All of them are in the list, as they are in this version. {hide}</Note>;
    return <Note title={`${plural(state.count, "built-in page")} ${state.count === 1 ? "is" : "are"} back.`}><span className="flex flex-wrap gap-x-3"><Button type="button" variant="link" className="px-0" onClick={onShow}>Show the built-in pages</Button>{hide}</span></Note>;
  };
  return { busy: state?.is === "running", restore, note };
}
