import * as React from "react"

import { cn } from "@/lib/utils"
import { boxClass } from "./field"

function Textarea({ className, ...props }: React.ComponentProps<"textarea">) {
  return (
    <textarea
      data-slot="textarea"
      className={cn(
        boxClass,
        "flex field-sizing-content h-auto min-h-16 py-1.5 leading-normal",
        className
      )}
      {...props}
    />
  )
}

export { Textarea }
