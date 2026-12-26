import { useRef } from "react";

import type { ToolPage } from "@/api/admin/hooks/tools";
import { useElementWidth } from "@/hooks/useElementWidth";
import { toolPath } from "@/lib/toolPath";
import { Answer } from "./Answer";
import { FromCall } from "./FromCall";
import { Runs } from "./Runs";
import { TryForm } from "./TryForm";
import type { Trying } from "./useTrying";

const BESIDE = 1000;
const COLUMN = "grid grid-cols-[minmax(0,1fr)] content-start gap-3.5";

/** Runs a tool for real with values typed here, and shows what an assistant would get (#3443). */
export function TryTab({ tool, trying, currentPath, onNavigate }: { tool: ToolPage; trying: Trying; currentPath: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  const box = useRef<HTMLDivElement>(null);
  const beside = useElementWidth(box, BESIDE) >= BESIDE;
  const from = new URLSearchParams(currentPath.replace(/^[^?]*/, "").replace(/#.*$/, "")).get("from");
  return (
    <div ref={box} className={COLUMN}>
      {from && <FromCall key={from} id={from} trying={trying} onHide={() => onNavigate(toolPath(tool.name, "try"), { replace: true })} go={onNavigate} />}
      <div className={beside ? "grid grid-cols-2 items-start gap-3.5" : COLUMN}>
        <div className={COLUMN}><TryForm tool={tool} trying={trying} go={onNavigate} /></div>
        <div className={COLUMN}><Answer tool={tool} trying={trying} go={onNavigate} /><Runs tool={tool} trying={trying} go={onNavigate} /></div>
      </div>
    </div>
  );
}
