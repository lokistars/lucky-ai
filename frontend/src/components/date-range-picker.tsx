import { Popover } from "@base-ui/react/popover";
import { CalendarDays } from "lucide-react";
import { useState } from "react";
import type { DateRange } from "react-day-picker";

import { Calendar } from "@/components/ui/calendar";
import { cn, fmtDate } from "@/lib/utils";

const parse = (s: string) => (s ? new Date(`${s}T00:00:00`) : undefined);

interface DateRangePickerProps {
  from: string;
  to: string;
  onRangeChange: (from: string, to: string) => void;
  className?: string;
}

export function DateRangePicker({ from, to, onRangeChange, className }: DateRangePickerProps) {
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState<DateRange | undefined>({ from: parse(from), to: parse(to) });

  const handleSelect = (range?: DateRange) => {
    setDraft(range);
    if (range?.from && range.to) {
      onRangeChange(fmtDate(range.from), fmtDate(range.to));
      setOpen(false);
    }
  };

  return (
    <Popover.Root
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (next) setDraft({ from: parse(from), to: parse(to) });
      }}
    >
      <Popover.Trigger
        aria-label="选择日期区间"
        className={cn(
          "flex h-8 items-center gap-1.5 rounded-md border px-2.5 text-xs transition-colors outline-none hover:bg-accent",
          "data-[popup-open]:border-ring focus-visible:ring-ring/50 focus-visible:ring-[3px]",
          className,
        )}
      >
        <CalendarDays className="size-3.5 text-muted-foreground" />
        <span className="tabular-nums">
          {from} ~ {to}
        </span>
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Positioner className="z-50">
          <Popover.Popup className="origin-top rounded-lg border bg-popover p-2 text-popover-foreground shadow-md outline-none">
            <Calendar
              mode="range"
              numberOfMonths={2}
              defaultMonth={parse(from)}
              selected={draft}
              onSelect={handleSelect}
            />
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  );
}
