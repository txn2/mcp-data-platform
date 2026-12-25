import { Segments } from "../parts/Segments";
import { CODE_NAMES, CODE_PARTS, codePartOf, type CodePart as Part } from "../page/tabs";
import type { One } from "../page/useOne";
import { FlowPart } from "../flow/FlowPart";
import { LibrariesPart } from "../libraries/LibrariesPart";
import { VersionsPart } from "../versions/VersionsPart";
import { SourcePart } from "./SourcePart";
import { TestsPart } from "./TestsPart";

const nameOf = (part: Part, library: boolean) => (library && part === "flow" ? "Functions" : CODE_NAMES[part]);

function Shown({ part, one }: { part: Part; one: One }) {
  switch (part) {
    case "flow": return <FlowPart one={one} />;
    case "tests": return <TestsPart one={one} />;
    case "libraries": return <LibrariesPart one={one} />;
    case "versions": return <VersionsPart one={one} />;
    default: return <SourcePart key={one.id} one={one} />;
  }
}

/** The code of an automation: to read and change, its tests, its steps and every version of it. */
export function CodePart({ one, part }: { one: One; part?: string }) {
  const at = codePartOf(part);
  return (
    <>
      <div className="flex"><Segments label="View of the code" now={at} onShow={(to) => one.open(to)} options={CODE_PARTS.map((p) => [p, nameOf(p, one.row.library)])} /></div>
      <Shown part={at} one={one} />
    </>
  );
}
