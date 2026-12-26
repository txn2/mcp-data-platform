import { useRef } from "react";

import type { ToolPage } from "@/api/admin/hooks/tools";
import { useElementWidth } from "@/hooks/useElementWidth";
import { toolPath } from "@/lib/toolPath";
import { About } from "./About";
import { Access } from "./Access";
import { Arguments } from "./Arguments";
import { Description } from "./Description";

const BESIDE = 860;
const COLUMN = "grid grid-cols-[minmax(0,1fr)] content-start gap-3.5";

/** What a tool is told to assistants as, what it takes, and who may use it (#3442). */
export function Overview({ tool, onRead, go }: { tool: ToolPage; onRead: () => Promise<ToolPage | undefined>; go: (path: string) => void }) {
  const box = useRef<HTMLDivElement>(null);
  const beside = useElementWidth(box, 1000) >= BESIDE;
  const text = <Description key="text" tool={tool} onRead={onRead} />;
  const access = <Access key="access" access={tool.access} rulesPath={toolPath(tool.name, "visibility")} go={go} />;
  const args = <Arguments key="args" tool={tool} />;
  const about = <About key="about" tool={tool} go={go} />;
  return (
    <div ref={box} className={beside ? "grid grid-cols-[minmax(0,1fr)_20rem] items-start gap-3.5" : ""}>
      <div className={COLUMN}>{beside ? [text, args] : [text, access, args, about]}</div>
      {beside && <div className={COLUMN}>{access}{about}</div>}
    </div>
  );
}
