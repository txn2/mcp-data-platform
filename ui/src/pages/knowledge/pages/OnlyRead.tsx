import { LockKeyhole } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { DetailPage } from "@/components/ui/detail";
import { Say } from "@/components/ui/say";
import type { Navigate } from "../parts/KnowledgeFrame";
import type { Up } from "../parts/ThingPage";
import { PAGES_PATH } from "./address";

/** Somebody who only reads followed a link to a form. */
export function OnlyRead({ up, onNavigate }: { up: Up; onNavigate: Navigate }) {
  return (
    <DetailPage crumbs={[up.home, up]} word="page" name="Page">
      <Card className="px-5 py-0">
        <Say icon={LockKeyhole} title="You can only read Knowledge" actions={<Button type="button" onClick={() => onNavigate(PAGES_PATH)}>Go to the list of pages</Button>}>An administrator can let you write pages. If something on a page is wrong, open it and use Feedback.</Say>
      </Card>
    </DetailPage>
  );
}
