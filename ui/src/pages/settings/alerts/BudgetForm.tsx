import { useState } from "react";
import { Archive } from "lucide-react";

import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { SizeField } from "@/components/ui/quantity-field";
import { Sheet } from "@/components/ui/sheet";
import { formatBytes } from "@/lib/format";
import type { PickSource } from "@/lib/picker";
import type { ThingForm } from "../section/Things";

export interface Budget {
  bucket: string;
  bytes: number;
}

export const MAX_BYTES = 1024 ** 5;
const MB = 1024 ** 2;

interface Seen {
  bucket: string;
  bytes: number;
}

/** How much one bucket may hold, chosen from the buckets the portal has seen. */
export function BudgetForm({ thing, others, onClose, onDone, buckets }: ThingForm<Budget> & { buckets: Seen[] | undefined }) {
  const start = { bucket: null, bytes: null, ...thing };
  const [bucket, setBucket] = useState<string | null>(start.bucket);
  const [bytes, setBytes] = useState<number | null>(start.bytes);
  const [title, act] = thing ? ["Change the budget", "Change"] : ["Add a budget", "Add"];
  return (
    <Sheet
      open
      onClose={onClose}
      title={title}
      about="It works once you save the section."
      dirty={bucket !== start.bucket || bytes !== start.bytes}
      onSubmit={() => onDone({ bucket: bucket!, bytes: bytes! })}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">{act}</Button></>}
    >
      <div className="grid gap-5">
        {thing ? (
          <div className="grid gap-0.5"><span className="font-semibold">Bucket</span><span className="wrap-anywhere">{thing.bucket}</span></div>
        ) : (
          <PickOneField label="Bucket" required missing="Choose the bucket." source={bucketsOf(buckets, others)} value={bucket} onChange={setBucket} />
        )}
        <SizeField label="The most it may hold" required min={MB} max={MAX_BYTES} units={["MB", "GB", "TB"]} example="500 GB" value={bytes} onChange={setBytes} help="The levels under “When to tell people” are measured against this. The bucket still takes files when it is over." />
      </div>
    </Sheet>
  );
}

const bucketsOf = (buckets: Seen[] | undefined, others: Budget[]): PickSource => ({
  word: ["bucket", "buckets"],
  placeholder: "Search the buckets",
  loading: !buckets,
  items: buckets?.map((b) => ({ id: b.bucket, name: b.bucket, icon: Archive, detail: `${formatBytes(b.bytes)} now`, reason: others.some((o) => o.bucket === b.bucket) ? "Has a budget already" : undefined })),
});
