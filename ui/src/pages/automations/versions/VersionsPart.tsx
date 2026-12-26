import { useState } from "react";

import type { One } from "../page/useOne";
import { useParams } from "../parts/useParams";
import { GoBackSheet } from "./GoBackSheet";
import { OneVersion } from "./OneVersion";
import { VersionList } from "./VersionList";

/** Every version that was saved, and one of them compared with another (#3418). */
export function VersionsPart({ one }: { one: One }) {
  const { get } = useParams(one.currentPath, one.go);
  const [back, setBack] = useState<number | null>(null);
  const version = Number(get("version"));
  return (
    <>
      {version > 0 ? <OneVersion one={one} version={version} onBack={setBack} /> : <VersionList one={one} onBack={setBack} />}
      {back !== null && <GoBackSheet one={one} version={back} onClose={() => setBack(null)} />}
    </>
  );
}
