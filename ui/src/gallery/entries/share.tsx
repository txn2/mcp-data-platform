import { useEffect, useState, type ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ShareDialog, type ShareTarget } from "@/components/ShareDialog";
import { Button } from "@/components/ui/button";
import { useAuthStore } from "@/stores/auth";
import { YOU } from "../shareServer";
import { LONG_NAME, type GalleryEntry } from "../types";

/** Answers of the gallery's own, so that access can be given and taken away here. */
let served: Promise<unknown> | undefined;
const serve = () => (served ??= Promise.all([import("@/mocks/browser"), import("../shareServer")]).then(([{ worker }, { shareHandlers }]) => worker.use(...shareHandlers)));

function Served({ children }: { children: ReactNode }) {
  const [ready, setReady] = useState(false);
  const [client] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }));
  useEffect(() => {
    useAuthStore.setState({ user: { email: YOU, is_admin: false, tools: [] } as unknown as ReturnType<typeof useAuthStore.getState>["user"] });
    void serve().then(() => setReady(true));
  }, []);
  return ready ? <QueryClientProvider client={client}>{children}</QueryClientProvider> : null;
}

/** A button that opens the dialog on one of the gallery's items. */
function Shared({ label, id, type = "asset", name = "Weekly sales by store", ownerEmail = YOU }: Partial<ShareTarget> & { label: string; id: string }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button variant="outline" wrap onClick={() => setOpen(true)}>{label}</Button>
      {open && <Served><ShareDialog open onOpenChange={setOpen} target={{ type, id, name, ownerEmail }} /></Served>}
    </>
  );
}

const MARCUS = "marcus.webb@example.com";

export const share: GalleryEntry = {
  id: "share",
  title: "Share",
  covers: [],
  use: "to say who can open one item: people, personas, guests by email, a link, and a post to a channel.",
  avoid: "who works on a project or can change a setting, which is Access on its own page.",
  specimens: [
    { name: "The access list", show: () => <><Shared label="People, a persona and a guest" id="gs-typical" /><Shared label="Not shared yet" id="gs-nobody" /><Shared label="Someone is asking" id="gs-asked" /></> },
    { name: "The link", show: () => <><Shared label="Anyone with the link" id="gs-public" /><Shared label="A link that has ended" id="gs-ended" /><Shared label="Anyone who can sign in" id="gs-signed-in" /><Shared label="Posts and an older link" id="gs-posted" /></> },
    { name: "Not the owner", show: () => <><Shared label="An editor, who can add viewers" id="gs-editor" ownerEmail={MARCUS} /><Shared label="Someone who cannot share it" id="gs-reader" ownerEmail={MARCUS} /></> },
    { name: "Other items", show: () => <><Shared label="A file" id="gs-file" type="resource" name="Store list.csv" /><Shared label="A collection" id="gs-collection" type="collection" name="Quarterly review" /><Shared label="A prompt" id="gs-prompt" type="prompt" name="Summarize a week of sales" /></> },
    { name: "Many people, and the longest names", show: () => <Shared label="43 people and personas" id="gs-long" name={LONG_NAME} /> },
    { name: "Loading, and not loaded", show: () => <><Shared label="Loading" id="gs-loads" /><Shared label="Not loaded" id="gs-fails" /></> },
  ],
};
