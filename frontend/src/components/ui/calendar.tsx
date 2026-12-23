import { ChevronLeft, ChevronRight } from "lucide-react";
import { DayPicker, type DayPickerProps } from "react-day-picker";

import { cn } from "@/lib/utils";

export function Calendar({ className, classNames, showOutsideDays = true, ...props }: DayPickerProps) {
  return (
    <DayPicker
      showOutsideDays={showOutsideDays}
      className={cn("p-2", className)}
      classNames={{
        months: "relative flex flex-col gap-3 sm:flex-row sm:gap-4",
        month: "flex flex-col gap-3",
        month_caption: "relative flex h-8 items-center justify-center",
        caption_label: "text-sm font-medium",
        nav: "absolute inset-x-0 top-0 flex items-center justify-between",
        button_previous: "size-7 rounded-md border bg-transparent p-0 opacity-60 transition-opacity hover:opacity-100",
        button_next: "size-7 rounded-md border bg-transparent p-0 opacity-60 transition-opacity hover:opacity-100",
        month_grid: "w-full border-collapse",
        weekdays: "flex",
        weekday: "w-9 rounded-md text-[0.8rem] font-normal text-muted-foreground",
        weeks: "mt-1 flex flex-col gap-0.5",
        week: "flex w-full",
        day: "relative size-9 p-0 text-center text-sm",
        day_button:
          "flex size-9 items-center justify-center rounded-md text-sm font-normal transition-colors hover:bg-accent hover:text-accent-foreground",
        selected: "bg-brand text-brand-foreground hover:bg-brand hover:text-brand-foreground",
        range_start: "rounded-l-md rounded-r-none",
        range_end: "rounded-r-md rounded-l-none",
        range_middle: "rounded-none bg-brand/15 text-foreground hover:bg-brand/20",
        today: "bg-accent text-accent-foreground",
        outside: "text-muted-foreground opacity-40",
        disabled: "pointer-events-none text-muted-foreground opacity-40",
        hidden: "invisible",
        ...classNames,
      }}
      components={{
        Chevron: ({ orientation, className: chevronClass, ...chevronProps }) => {
          const Icon = orientation === "left" ? ChevronLeft : ChevronRight;
          return <Icon className={cn("size-4", chevronClass)} {...chevronProps} />;
        },
      }}
      {...props}
    />
  );
}
