"use client"

import { Dialog as DialogPrimitive } from "@base-ui/react/dialog"
import type { ReactNode } from "react"
import { X } from "lucide-react"
import { Button } from "@/components/ui/button"

export function DialogBox({ open, onOpenChange, title, description, children, dismissible = true }: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  description?: string
  children: ReactNode
  dismissible?: boolean
}) {
  return (
    <DialogPrimitive.Root open={open} onOpenChange={(value) => { if (dismissible) onOpenChange(value) }}>
      <DialogPrimitive.Portal>
        <DialogPrimitive.Backdrop className="fixed inset-0 z-50 bg-black/65" />
        <DialogPrimitive.Popup className="fixed left-1/2 top-1/2 z-50 max-h-[85vh] w-[min(42rem,calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 overflow-y-auto rounded-xl border border-border bg-card p-6 text-foreground shadow-2xl outline-none">
          <DialogPrimitive.Title className="pr-8 text-lg font-semibold">{title}</DialogPrimitive.Title>
          {description && <DialogPrimitive.Description className="mt-2 text-sm text-muted-foreground">{description}</DialogPrimitive.Description>}
          <DialogPrimitive.Close render={<Button variant="ghost" size="icon-sm" aria-label="Close dialog" disabled={!dismissible} className="absolute right-4 top-4"><X /></Button>} />
          <div className="mt-5">{children}</div>
        </DialogPrimitive.Popup>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  )
}
