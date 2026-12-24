import { useState } from "react";
import { House, TriangleAlert } from "lucide-react";
import { Button } from "@/components/ui/button";
import { LoadingRows, Say } from "@/components/ui/say";

/** What stands in for a page while it is fetched. */
export function PageLoading() {
  return <LoadingRows rows={5} />;
}

/** What stands in for a page that did not arrive, or stopped working while it was drawn. */
export function PageFailed({ onHome }: { onHome: () => void }) {
  const [reloading, setReloading] = useState(false);
  const reload = () => {
    setReloading(true);
    window.location.reload();
  };
  return (
    <Say
      error
      icon={TriangleAlert}
      title="This page stopped working"
      actions={
        <>
          <Button onClick={reload} busy={reloading && "Opening"}>Open it again</Button>
          <Button variant="outline" onClick={onHome}><House aria-hidden />Go to Home</Button>
        </>
      }
    >
      The rest of the portal still works. If it happens again, tell an administrator which page it was.
    </Say>
  );
}
