import { Select as SelectPrimitive } from "@base-ui/react/select";
import { Check, ChevronDown, Search } from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { cn } from "@/lib/utils";

export interface SelectOption {
  value: string;
  label: ReactNode;
  disabled?: boolean;
}

interface SelectProps {
  value: string;
  onValueChange: (value: string) => void;
  options: SelectOption[];
  placeholder?: string;
  disabled?: boolean;
  searchable?: boolean;
  side?: "top" | "bottom";
  className?: string;
  contentClassName?: string;
  id?: string;
  "aria-label"?: string;
}

const FIXED_DOWN_COLLISION = { side: "none", align: "shift", fallbackAxisSide: "none" } as never;

export function Select({
  value,
  onValueChange,
  options,
  placeholder = "请选择",
  disabled,
  searchable = false,
  side = "bottom",
  className,
  contentClassName,
  id,
  "aria-label": ariaLabel,
}: SelectProps) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (open && searchable) {
      const raf = requestAnimationFrame(() => inputRef.current?.focus());
      return () => cancelAnimationFrame(raf);
    }
  }, [open, searchable]);

  const q = query.trim().toLowerCase();
  const filtered =
    searchable && q
      ? options.filter((o) => {
          const text = typeof o.label === "string" ? o.label : o.value;
          return text.toLowerCase().includes(q);
        })
      : options;

  return (
    <SelectPrimitive.Root
      value={value}
      onValueChange={(next) => {
        if (next !== null) onValueChange(next);
      }}
      onOpenChange={(v) => {
        setOpen(v);
        if (!v) setQuery("");
      }}
      items={filtered}
      disabled={disabled}
    >
      <SelectPrimitive.Trigger
        id={id}
        aria-label={ariaLabel}
        className={cn(
          "flex h-9 w-full min-w-0 items-center justify-between gap-2 rounded-md border border-input bg-transparent px-2.5 text-sm whitespace-nowrap shadow-xs outline-none transition-[color,box-shadow] select-none",
          "focus-visible:border-ring focus-visible:ring-ring/50 focus-visible:ring-[3px]",
          "data-[popup-open]:border-ring disabled:cursor-not-allowed disabled:opacity-50 dark:bg-input/30",
          className,
        )}
      >
        <SelectPrimitive.Value placeholder={placeholder} className="truncate">
          {(value: string | null) => {
            const option = typeof value === "string" ? options.find((item) => item.value === value) : undefined;
            return option ? option.label : placeholder;
          }}
        </SelectPrimitive.Value>
        <SelectPrimitive.Icon className="shrink-0 text-muted-foreground">
          <ChevronDown className="size-4" />
        </SelectPrimitive.Icon>
      </SelectPrimitive.Trigger>
      <SelectPrimitive.Portal>
        <SelectPrimitive.Positioner
          side={side}
          sideOffset={4}
          align="start"
          alignItemWithTrigger={false}
          className="z-50"
          collisionAvoidance={FIXED_DOWN_COLLISION}
        >
          <SelectPrimitive.Popup
            className={cn(
              "thin-scrollbar max-h-80 min-w-[var(--anchor-width)] overflow-y-auto rounded-md border bg-popover p-1 text-popover-foreground shadow-md outline-none",
              contentClassName,
            )}
          >
            {searchable && (
              <div className="sticky top-0 z-10 -mt-1 -mx-1 mb-1 border-b bg-popover px-1 pt-1 pb-1">
                <div className="flex items-center gap-1.5 rounded-sm bg-muted/60 px-2 py-1.5">
                  <Search className="size-3.5 shrink-0 text-muted-foreground" />
                  <input
                    ref={inputRef}
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    onKeyDown={(e) => e.stopPropagation()}
                    placeholder="搜索模型…"
                    className="w-full bg-transparent text-xs outline-none placeholder:text-muted-foreground"
                  />
                </div>
              </div>
            )}
            {filtered.map((option) => (
              <SelectPrimitive.Item
                key={option.value}
                value={option.value}
                disabled={option.disabled}
                className="relative flex w-full cursor-default items-center gap-2 rounded-sm py-1.5 pr-8 pl-2 text-sm outline-none select-none data-[disabled]:pointer-events-none data-[disabled]:opacity-50 data-[highlighted]:bg-accent data-[highlighted]:text-accent-foreground"
              >
                <SelectPrimitive.ItemIndicator className="absolute right-2 flex size-3.5 items-center justify-center">
                  <Check className="size-4" />
                </SelectPrimitive.ItemIndicator>
                <SelectPrimitive.ItemText>{option.label}</SelectPrimitive.ItemText>
              </SelectPrimitive.Item>
            ))}
            {filtered.length === 0 && (
              <div className="px-2 py-4 text-center text-xs text-muted-foreground">无匹配模型</div>
            )}
          </SelectPrimitive.Popup>
        </SelectPrimitive.Positioner>
      </SelectPrimitive.Portal>
    </SelectPrimitive.Root>
  );
}
