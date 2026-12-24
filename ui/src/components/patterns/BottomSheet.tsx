import type { ReactNode } from "react";

import { Sheet } from "@/components/ui/sheet";

/** Choices that rise from the bottom of a phone's screen: a title, what is chosen, and buttons that stay in view. */
export function BottomSheet({ open, onOpenChange, title, children, footer }: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  children: ReactNode;
  footer?: ReactNode;
}) {
  return (
    <Sheet kind="small" open={open} onClose={() => onOpenChange(false)} title={title} dirty={false} startAt="title" footer={footer}>
      {children}
    </Sheet>
  );
}
