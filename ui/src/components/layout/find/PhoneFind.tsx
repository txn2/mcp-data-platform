import { useRef } from "react";
import * as DialogPrimitive from "@radix-ui/react-dialog";
import { Button } from "@/components/ui/button";
import { useOpenedFrom } from "@/lib/openedFrom";
import { FindBox } from "./FindBox";

/** Search on a phone: the whole screen, with the keyboard up. */
export function PhoneFind({ open, onClose, onGo }: { open: boolean; onClose: () => void; onGo: (path: string) => void }) {
  const field = useRef<HTMLInputElement>(null);
  const opened = useOpenedFrom();
  return (
    <DialogPrimitive.Root open={open} onOpenChange={(next) => { if (!next) onClose(); }}>
      <DialogPrimitive.Portal>
        <DialogPrimitive.Content
          aria-describedby={undefined}
          className="fixed inset-0 z-50 flex flex-col bg-card pt-[max(0.5rem,env(safe-area-inset-top))] pb-[env(safe-area-inset-bottom)] outline-none"
          onOpenAutoFocus={(e) => { e.preventDefault(); opened.remember(); field.current?.focus(); }}
          onCloseAutoFocus={(e) => { e.preventDefault(); opened.goBack(); }}
        >
          <div className="flex items-center justify-between pr-1.5 pl-4">
            <DialogPrimitive.Title className="font-semibold">Search</DialogPrimitive.Title>
            <Button type="button" variant="link" onClick={onClose}>Cancel</Button>
          </div>
          <FindBox full field={field} onGo={onGo} onDone={onClose} />
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}
