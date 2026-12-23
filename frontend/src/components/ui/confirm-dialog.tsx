import { AlertDialog as AlertDialogPrimitive } from "@base-ui/react/alert-dialog";
import { Loader2, Save } from "lucide-react";
import { type ReactNode, useState } from "react";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

interface ConfirmDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: ReactNode;
  description?: ReactNode;
  confirmLabel?: string;
  cancelLabel?: string;
  destructive?: boolean;
  loading?: boolean;
  onConfirm?: () => void | Promise<void>;
  saveLabel?: string;
  onSave?: () => void | Promise<void>;
}

export function ConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel = "确认",
  cancelLabel = "取消",
  destructive = true,
  loading = false,
  onConfirm,
  saveLabel,
  onSave,
}: ConfirmDialogProps) {
  const [saving, setSaving] = useState(false);
  const busy = loading || saving;

  const handleSave = async () => {
    if (!onSave || saving) return;
    setSaving(true);
    try {
      await onSave();
    } finally {
      setSaving(false);
    }
  };

  return (
    <AlertDialogPrimitive.Root open={open} onOpenChange={(next) => onOpenChange(next)}>
      <AlertDialogPrimitive.Portal>
        <AlertDialogPrimitive.Backdrop className="fixed inset-0 z-[60] bg-black/45 backdrop-blur-[1px]" />
        <AlertDialogPrimitive.Popup
          className={cn(
            "fixed top-1/2 left-1/2 z-[60] w-[calc(100%-2rem)] max-w-md -translate-x-1/2 -translate-y-1/2 rounded-xl border bg-card text-card-foreground shadow-2xl outline-none",
          )}
        >
          <div className="flex flex-col gap-2 px-5 pt-5 pb-4">
            <AlertDialogPrimitive.Title className="text-base font-semibold">{title}</AlertDialogPrimitive.Title>
            {description ? (
              <AlertDialogPrimitive.Description className="text-xs leading-6 text-muted-foreground">
                {description}
              </AlertDialogPrimitive.Description>
            ) : null}
          </div>
          <div className="flex items-center justify-end gap-2 border-t px-5 py-3">
            <Button variant="ghost" size="sm" onClick={() => onOpenChange(false)} disabled={busy}>
              {cancelLabel}
            </Button>
            {saveLabel ? (
              <Button variant="outline" size="sm" onClick={() => void handleSave()} disabled={busy}>
                {saving ? <Loader2 className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
                {saveLabel}
              </Button>
            ) : null}
            <Button variant={destructive ? "destructive" : "brand"} size="sm" onClick={onConfirm} disabled={busy}>
              {loading ? <Loader2 className="size-3.5 animate-spin" /> : null}
              {confirmLabel}
            </Button>
          </div>
        </AlertDialogPrimitive.Popup>
      </AlertDialogPrimitive.Portal>
    </AlertDialogPrimitive.Root>
  );
}
