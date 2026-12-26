import { Segments } from "../parts/Segments";
import { CODE_NAMES, codePartOf, codePartsOf, type CodePart as Part } from "../page/tabs";
import type { One } from "../page/useOne";
import { LibraryFunctions } from "../flow/FlowPart";
import { LibrariesPart } from "../libraries/LibrariesPart";
import { VersionsPart } from "../versions/VersionsPart";
import { SourcePart } from "./SourcePart";
import { TestsPart } from "./TestsPart";

function Shown({ part, one }: { part: Part; one: One }) {
  switch (part) {
    case "flow": return <LibraryFunctions one={one} />;
    case "tests": return <TestsPart one={one} />;
    case "libraries": return <LibrariesPart one={one} />;
    case "versions": return <VersionsPart one={one} />;
    default: return <SourcePart key={one.id} one={one} />;
  }
}

/** The code of an automation: to read and change, its tests, every version of it and the libraries it uses. */
export function CodePart({ one, part }: { one: One; part?: string }) {
  const at = codePartOf(part);
  return (
    <>
      <div className="flex"><Segments label="View of the code" now={at} onShow={(to) => one.open(to)} options={codePartsOf(one.row).map((p) => [p, CODE_NAMES[p]])} /></div>
      <Shown part={at} one={one} />
    </>
  );
}
