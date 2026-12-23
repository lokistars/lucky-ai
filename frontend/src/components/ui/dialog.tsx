import { Dialog as DialogPrimitive } from "@base-ui/react/dialog";
import { X } from "lucide-react";
import type { ReactNode, RefObject } from "react";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

interface DialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: ReactNode;
  description?: ReactNode;
  headerAction?: ReactNode;
  children: ReactNode;
  footer?: ReactNode;
  className?: string;
  container?: RefObject<HTMLElement | null>;
}

export function Dialog({
  open,
  onOpenChange,
  title,
  description,
  headerAction,
  children,
  footer,
  className,
  container,
}: DialogProps) {
  const contained = Boolean(container);
  const positionClass = contained
    ? "absolute top-1/2 left-1/2 -translate-x-1/2 -translate-y-1/2"
    : "fixed top-1/2 left-1/2 -translate-x-1/2 -translate-y-1/2";
  return (
    <DialogPrimitive.Root open={open} onOpenChange={(next) => onOpenChange(next)}>
      <DialogPrimitive.Portal container={container}>
        <DialogPrimitive.Backdrop
          className={cn("z-50 bg-black/45 backdrop-blur-[1px]", contained ? "absolute inset-0" : "fixed inset-0")}
        />
        <DialogPrimitive.Popup
          className={cn(
            "z-50 flex max-h-[90vh] w-[calc(100%-2rem)] max-w-lg flex-col overflow-hidden rounded-xl border bg-card text-card-foreground shadow-2xl outline-none",
            positionClass,
            className,
          )}
        >
          <div className="flex items-start justify-between gap-4 border-b px-5 py-4">
            <div className="min-w-0">
              <DialogPrimitive.Title className="truncate text-base font-semibold">{title}</DialogPrimitive.Title>
              {description ? (
                <DialogPrimitive.Description className="mt-1 text-xs text-muted-foreground">
                  {description}
                </DialogPrimitive.Description>
              ) : null}
            </div>
            {headerAction ? <div className="flex shrink-0 items-center gap-2">{headerAction}</div> : null}
            <Button variant="ghost" size="icon-sm" onClick={() => onOpenChange(false)} aria-label="关闭">
              <X className="size-4" />
            </Button>
          </div>
          <div className="thin-scrollbar min-h-0 flex-1 overflow-y-auto px-5 py-4">{children}</div>
          {footer ? <div className="flex items-center justify-end gap-2 border-t px-5 py-3">{footer}</div> : null}
        </DialogPrimitive.Popup>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}
