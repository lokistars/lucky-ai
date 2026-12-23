import { Popover } from "@base-ui/react/popover";
import { Check, ChevronsUpDown, Plus, X } from "lucide-react";
import { useMemo, useState } from "react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";

const FIXED_DOWN_COLLISION = { side: "none", align: "shift", fallbackAxisSide: "none" } as never;

interface ModelSelectProps {
  value: string[];
  onChange: (models: string[]) => void;
  options: string[];
}

export function ModelSelect({ value, onChange, options }: ModelSelectProps) {
  const [open, setOpen] = useState(false);
  const [filter, setFilter] = useState("");
  const [custom, setCustom] = useState("");
  const [collapsed, setCollapsed] = useState(true);

  const candidates = useMemo(() => {
    const set = new Set([...options, ...value]);
    const q = filter.trim().toLowerCase();
    return [...set].filter((m) => !q || m.toLowerCase().includes(q));
  }, [options, value, filter]);

  const toggle = (m: string) => onChange(value.includes(m) ? value.filter((v) => v !== m) : [...value, m]);

  const addCustom = () => {
    const m = custom.trim();
    if (!m) return;
    if (!value.includes(m)) onChange([...value, m]);
    setCustom("");
  };

  return (
    <Popover.Root open={open} onOpenChange={(v) => setOpen(v)}>
      <Popover.Trigger
        render={(props) => {
          const { onClick, ...rest } = props;
          return (
            <button
              {...rest}
              type="button"
              onClick={(e) => {
                if ((e.target as HTMLElement).closest("[data-arrow]")) onClick?.(e);
              }}
              className={cn(
                "flex min-h-9 w-full items-center gap-1.5 rounded-md border border-input bg-transparent px-2 py-1.5 text-left text-xs",
                "focus-visible:border-ring focus-visible:ring-ring/50 focus-visible:ring-[3px] focus-visible:outline-none",
                "data-[popup-open]:border-ring data-[popup-open]:ring-ring/50 data-[popup-open]:ring-[3px]",
              )}
            >
              <span className="flex min-w-0 flex-1" onClick={(e) => e.stopPropagation()}>
                {value.length === 0 ? (
                  <span className="py-0.5 text-muted-foreground">点击右侧箭头选择模型，或先点「获取模型」</span>
                ) : (
                  <span className="flex flex-wrap items-center gap-1">
                    {(collapsed ? value.slice(0, 3) : value).map((m) => (
                      <Badge key={m} variant="secondary" className="font-mono font-normal">
                        {m}
                        <span
                          role="button"
                          tabIndex={0}
                          aria-label={`移除 ${m}`}
                          className="rounded-full text-muted-foreground hover:text-foreground focus-visible:outline-none"
                          onClick={(e) => {
                            e.stopPropagation();
                            toggle(m);
                          }}
                          onKeyDown={(e) => {
                            if (e.key === "Enter" || e.key === " ") {
                              e.preventDefault();
                              e.stopPropagation();
                              toggle(m);
                            }
                          }}
                        >
                          <X className="size-3" />
                        </span>
                      </Badge>
                    ))}
                    {value.length > 3 && (
                      <span
                        role="button"
                        tabIndex={0}
                        className="inline-flex cursor-pointer items-center gap-1 rounded-full border px-2 py-0.5 font-mono text-[11px] font-medium leading-5 hover:bg-accent"
                        onClick={() => setCollapsed((c) => !c)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            setCollapsed((c) => !c);
                          }
                        }}
                      >
                        {collapsed ? `+${value.length - 3}` : "收起"}
                      </span>
                    )}
                  </span>
                )}
              </span>
              <span
                data-arrow
                className="shrink-0 cursor-pointer rounded p-1 text-muted-foreground hover:bg-accent hover:text-foreground"
              >
                <ChevronsUpDown className="size-3.5" />
              </span>
            </button>
          );
        }}
      />
      <Popover.Portal>
        <Popover.Positioner sideOffset={4} align="start" className="z-[60]" collisionAvoidance={FIXED_DOWN_COLLISION}>
          <Popover.Popup className="w-[var(--anchor-width)] max-w-[90vw] rounded-md border bg-popover p-2 text-popover-foreground shadow-md outline-none">
            <Input
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              placeholder="过滤模型…"
              className="h-8 px-2 text-xs font-mono"
            />
            <div className="mt-1.5 flex items-center justify-between px-1 text-[11px] text-muted-foreground">
              <span>
                候选模型{filter.trim() ? "（过滤后）" : ""}：{candidates.length}
              </span>
              <span className="flex gap-2">
                <button
                  type="button"
                  className="hover:text-foreground"
                  onClick={() => onChange(Array.from(new Set([...value, ...candidates])))}
                >
                  全选
                </button>
                <button type="button" className="hover:text-foreground" onClick={() => onChange([])}>
                  清空
                </button>
              </span>
            </div>
            <div className="thin-scrollbar mt-1 max-h-52 overflow-y-auto pr-0.5">
              {candidates.length === 0 && (
                <p className="px-1 py-3 text-center text-[11px] leading-relaxed text-muted-foreground">
                  暂无候选模型：点右侧「获取模型」拉取上游列表，
                  <br />
                  或在下方手动添加
                </p>
              )}
              {candidates.map((m) => {
                const on = value.includes(m);
                return (
                  <button
                    key={m}
                    type="button"
                    onClick={() => toggle(m)}
                    className={cn(
                      "flex w-full items-center gap-2 rounded px-2 py-1.5 text-left font-mono text-xs",
                      on ? "bg-accent/60 text-foreground" : "hover:bg-accent/40",
                    )}
                  >
                    <span
                      className={cn(
                        "flex size-4 shrink-0 items-center justify-center rounded border",
                        on ? "border-brand bg-brand text-brand-foreground" : "border-input bg-transparent",
                      )}
                    >
                      {on && <Check className="size-3" />}
                    </span>
                    <span className="truncate">{m}</span>
                  </button>
                );
              })}
            </div>
            <div className="mt-2 flex gap-1.5 border-t pt-2">
              <Input
                value={custom}
                onChange={(e) => setCustom(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") {
                    e.preventDefault();
                    addCustom();
                  }
                }}
                placeholder="手动添加模型（不在上游列表里的）"
                className="h-8 flex-1 px-2 text-xs font-mono"
              />
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="shrink-0 px-2"
                onClick={addCustom}
                title="添加到已选"
              >
                <Plus className="size-3.5" />
              </Button>
            </div>
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  );
}
