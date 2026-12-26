import { layOut } from "./layout";
import type { Pair } from "./topics";

/** The layout is worked out beside the page, which stays quick meanwhile. */
self.onmessage = ({ data }: MessageEvent<{ count: number; pairs: Pair[] }>) => {
  const layout = layOut(data.count, data.pairs);
  self.postMessage(layout, { transfer: [layout.x.buffer, layout.y.buffer] });
};
