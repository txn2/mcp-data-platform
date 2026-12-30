import { useSiteRefresh } from "@/api/sites/base";
import { mayChange, statusOf, useNewPicture, type Site, type SiteEnvironment } from "@/api/sites/site";
import { toast } from "@/lib/toast";
import { wordsOf } from "../words";

/** Has the preview of an environment made again (#3706), for somebody who may change the site and where there is a page to show. */
export function useAnotherPicture(site: Site, e: SiteEnvironment): { ask: () => void; busy: boolean } | undefined {
  const { mutate, isPending } = useNewPicture(site.name);
  const refresh = useSiteRefresh(site.name);
  if (!mayChange(site) || !e.release || statusOf(e) !== "online") return undefined;
  const ask = () =>
    mutate(e.name, {
      onSuccess: () => {
        toast({ text: `Creating a new preview of ${e.name}` });
        refresh();
      },
      onError: (x) => toast({ text: `The preview could not be created. ${wordsOf(x)}` }),
    });
  return { ask, busy: isPending || e.tile_asked === true };
}
