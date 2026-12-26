import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { newerVersion, toastWithUndo, type NewerVersion } from "@/api/changes";
import { useUnverifyAsset, useVerifyAsset } from "@/api/portal/hooks/assetMarks";
import { againAsset, useReadersSee } from "@/api/portal/hooks/assetPage";
import { usePublishLatest } from "@/api/portal/hooks/publishedVersion";
import { toast } from "@/lib/toast";
import type { AssetThing } from "./thing";

/** What the page can do at once, without a form. */
export function useAtOnce(thing: AssetThing) {
  const { id, asset } = thing;
  const see = useReadersSee(id);
  const publish = usePublishLatest();
  const [newer, setNewer] = useState<NewerVersion | null>(null);
  const qc = useQueryClient();
  const verify = useVerifyAsset();
  const unverify = useUnverifyAsset();
  const said = (what: string) => (e: Error) => toast({ text: `${what}: ${e.message}` });
  return {
    busy: publish.isPending,
    newer,
    look: () => againAsset(qc, id),
    /** Shows readers the version that is on the page, and no other. */
    readers: (version: number) => publish.mutate({ id, version }, {
      onSuccess: () => {
        setNewer(null);
        toastWithUndo(`Readers see version ${version}`, () => see.mutateAsync(thing.pinned ?? null), () => {});
      },
      onError: (e) => {
        const to = newerVersion(e);
        if (!to) return said("The change could not be saved")(e);
        setNewer(to);
        againAsset(qc, id);
      },
    }),
    unverify: () => {
      const { note, expires_at } = asset.verification ?? {};
      // Verifying again is of the newest version, so it takes the removal back only for that one.
      const same = asset.verification?.verified_version === asset.current_version;
      unverify.mutate(id, {
        onSuccess: () => toastWithUndo("The verification was removed", same ? () => verify.mutateAsync({ id, note, expires_at }) : undefined, () => {}),
        onError: said("The change could not be saved"),
      });
    },
  };
}
