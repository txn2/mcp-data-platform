import { Check, Copy } from "lucide-react";
import { IconButton } from "@/components/ui/button";
import { useCopy } from "@/lib/useCopy";

/** Copies one value that is too long to select by hand. */
export function CopyIcon({ text, what }: { text: string; what: string }) {
  const { copied, copy } = useCopy();
  return (
    <IconButton label={copied === "yes" ? "Copied" : copied === "no" ? "It could not be copied. Select it instead" : `Copy ${what}`} size="icon-xs" className="ml-1 align-middle" onClick={() => copy(text)}>
      {copied === "yes" ? <Check aria-hidden /> : <Copy aria-hidden />}
    </IconButton>
  );
}
