import { useEffect, useState } from "react";

import type { Layout } from "./layout";
import type { Network } from "./network";

/** Layouts that were worked out before, so that the tab opens at once the next time. */
const known = new WeakMap<Network, Promise<Layout>>();

/** Without a worker, or where a proxy forbids one, the page does it itself. */
const here = async ({ items, pairs }: Network): Promise<Layout> => (await import("./layout")).layOut(items.length, pairs);

function beside(net: Network): Promise<Layout> {
  if (typeof Worker === "undefined") return here(net);
  return new Promise((resolve, reject) => {
    const worker = new Worker(new URL("./layout.worker.ts", import.meta.url), { type: "module" });
    worker.onmessage = ({ data }: MessageEvent<Layout>) => {
      worker.terminate();
      resolve(data);
    };
    worker.onerror = () => {
      worker.terminate();
      here(net).then(resolve, reject);
    };
    worker.postMessage({ count: net.items.length, pairs: net.pairs });
  });
}

function layoutOf(net: Network): Promise<Layout> {
  const was = known.get(net);
  if (was) return was;
  const now = beside(net);
  known.set(net, now);
  return now;
}

export interface Laid {
  net: Network;
  layout: Layout;
}

/** A network with its layout. While a changed one is worked out, the last one stays. */
export function useLayout(net: Network | undefined): { laid?: Laid; stopped: boolean } {
  const [laid, setLaid] = useState<Laid>();
  const [stopped, setStopped] = useState(false);
  useEffect(() => {
    if (!net) return;
    let on = true;
    layoutOf(net).then((layout) => { if (on) setLaid({ net, layout }); }, () => { if (on) setStopped(true); });
    return () => { on = false; };
  }, [net]);
  return { laid: net && laid, stopped };
}
