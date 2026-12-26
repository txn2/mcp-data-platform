import { useRef, type ComponentProps } from "react";

import { useScrollStop } from "@/hooks/useScrollStop";

/** Lines of code in a written text. Lines wider than the text move inside their own box, by keyboard too. */
export function CodeBox(props: ComponentProps<"pre">) {
  const box = useRef<HTMLPreElement>(null);
  useScrollStop(box, "Code", true);
  return <pre ref={box} {...props} />;
}
