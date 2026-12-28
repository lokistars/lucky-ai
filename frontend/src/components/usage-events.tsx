import { CircleAlert, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";

import { DateRangePicker } from "@/components/date-range-picker";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/select";
import { Tooltip } from "@/components/ui/tooltip";
import { EMPTY_USAGE_FILTER, UsageFilterBar, type UsageFilterValues } from "@/components/usage-filter";
import { api } from "@/lib/api";
import type { APIKeyRec, ProviderRec, UsageEventsPage } from "@/lib/types";
import { cn, dayStartMs, fmtCompact, fmtDate, fmtNanoUSD } from "@/lib/utils";

type RangeKey = "1" | "7" | "30" | "custom";

const PRESETS: [RangeKey, string][] = [
  ["1", "今天"],
  ["7", "7 天"],
  ["30", "30 天"],
];

const PAGE_SIZES = [20, 50, 100] as const;

type PageSize = (typeof PAGE_SIZES)[number];

export function UsageEvents({
  gatewayKey,
  providers,
  keys,
}: {
  gatewayKey: string;
  providers: ProviderRec[];
  keys: APIKeyRec[];
}) {
  const [events, setEvents] = useState<UsageEventsPage | null>(null);
  const [range, setRange] = useState<RangeKey>("1");
  const [from, setFrom] = useState(() => fmtDate(new Date()));
  const [to, setTo] = useState(() => fmtDate(new Date()));
  const [offset, setOffset] = useState(0);
  const [pageSize, setPageSize] = useState<PageSize>(20);
  const [filter, setFilter] = useState<UsageFilterValues>(EMPTY_USAGE_FILTER);
  const [error, setError] = useState("");
  const [refreshing, setRefreshing] = useState(false);

  const window = useMemo(() => {
    const f = dayStartMs(from);
    const t = dayStartMs(to) + 86400000;
    return { from: f, to: t, valid: dayStartMs(from) <= dayStartMs(to) };
  }, [from, to]);

  const load = useCallback(async () => {
    if (!window.valid) return;
    try {
      const params = new URLSearchParams({
        from: String(window.from),
        to: String(window.to),
        limit: String(pageSize),
        offset: String(offset),
      });
      if (filter.provider) params.set("provider", filter.provider);
      if (filter.model) params.set("model", filter.model);
      if (filter.host) params.set("host", filter.host);
      if (filter.traceId) params.set("trace_id", filter.traceId);
      if (filter.key) params.set("key_id", filter.key);
      const data = await api<UsageEventsPage>(`/admin/usage/events?${params}`, gatewayKey);
      setEvents(data);
      setError("");
    } catch (e) {
      setError(String(e));
    }
  }, [gatewayKey, window, offset, pageSize, filter]);

  useEffect(() => {
    void load();
  }, [load]);

  const refresh = async () => {
    setRefreshing(true);
    try {
      await Promise.all([load(), new Promise((resolve) => setTimeout(resolve, 600))]);
    } finally {
      setRefreshing(false);
    }
  };

  const applyPreset = (days: 1 | 7 | 30) => {
    const t = new Date();
    setRange(String(days) as RangeKey);
    setTo(fmtDate(t));
    setFrom(fmtDate(new Date(t.getTime() - (days - 1) * 86400000)));
    setOffset(0);
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex rounded-md border p-0.5">
          {PRESETS.map(([d, label]) => (
            <button
              key={d}
              type="button"
              onClick={() => applyPreset(Number(d) as 1 | 7 | 30)}
              className={cn(
                "rounded-sm px-2.5 py-1 text-xs font-medium transition-colors",
                range === d ? "bg-accent text-foreground" : "text-muted-foreground hover:text-foreground",
              )}
            >
              {label}
            </button>
          ))}
        </div>
        <div className="flex items-center gap-2">
          <DateRangePicker
            from={from}
            to={to}
            onRangeChange={(f, t) => {
              setRange("custom");
              setFrom(f);
              setTo(t);
              setOffset(0);
            }}
          />
          <Button
            variant="outline"
            size="icon-sm"
            aria-label="刷新明细"
            disabled={refreshing}
            onClick={() => void refresh()}
          >
            <RefreshCw className={cn("size-3.5 [animation-duration:600ms]", refreshing && "animate-spin")} />
          </Button>
        </div>
      </div>

      <UsageFilterBar
        providers={providers}
        keys={keys}
        value={filter}
        onChange={(v) => {
          setFilter(v);
          setOffset(0);
        }}
      />

      {error && (
        <div className="flex items-center gap-2 rounded-md border border-destructive/30 bg-destructive/8 px-3 py-2 text-xs text-destructive">
          <CircleAlert className="size-3.5 shrink-0" />
          <span className="break-all">{error}</span>
        </div>
      )}

      {events ? (
        <>
          <div className="thin-scrollbar overflow-x-auto rounded-lg border">
            <table className="w-full text-left text-sm">
              <thead>
                <tr className="border-b bg-muted/40 text-xs text-muted-foreground">
                  <th className="px-4 py-2.5 font-medium">时间</th>
                  <th className="px-4 py-2.5 font-medium">Key</th>
                  <th className="px-4 py-2.5 font-medium">供应商</th>
                  <th className="px-4 py-2.5 font-medium">模型</th>
                  <th className="px-4 py-2.5 font-medium">方式</th>
                  <th className="px-4 py-2.5 text-right font-medium">输入</th>
                  <th className="px-4 py-2.5 text-right font-medium">输出</th>
                  <th className="px-4 py-2.5 text-right font-medium whitespace-nowrap">总 tokens</th>
                  <th className="px-4 py-2.5 text-right font-medium whitespace-nowrap">缓存读/写</th>
                  <th className="px-4 py-2.5 text-right font-medium whitespace-nowrap">费用</th>
                  <th className="px-4 py-2.5 font-medium">状态</th>
                  <th className="px-4 py-2.5 text-right font-medium">首字</th>
                  <th className="px-4 py-2.5 text-right font-medium">耗时</th>
                </tr>
              </thead>
              <tbody>
                {events.events.map((e) => (
                  <Tooltip key={e.id} content={e.trace_id ? `trace_id: ${e.trace_id}` : ""}>
                    <tr className="border-b last:border-b-0 hover:bg-muted/40">
                      <td className="px-4 py-2.5 text-xs text-muted-foreground">{new Date(e.ts).toLocaleString()}</td>
                      <td className="px-4 py-2.5 text-xs">
                        {e.key_name ? (
                          <Tooltip content={`key_id: ${e.key_id}`}>
                            <span className="font-medium">{e.key_name}</span>
                          </Tooltip>
                        ) : e.key_id ? (
                          <span className="font-mono text-muted-foreground">#{e.key_id}</span>
                        ) : (
                          <span className="text-muted-foreground">—</span>
                        )}
                      </td>
                      <td className="px-4 py-2.5 font-mono text-xs">
                        <div>{e.provider}</div>
                        {e.host && (
                          <div className="mt-0.5 font-normal text-muted-foreground tabular-nums">{e.host}</div>
                        )}
                      </td>
                      <td className="px-4 py-2.5 font-mono text-xs">
                        <div>{e.model}</div>
                        {e.upstream_model && (
                          <div className="mt-0.5 font-normal text-muted-foreground">→ {e.upstream_model}</div>
                        )}
                      </td>
                      <td className="px-4 py-2.5 text-xs text-muted-foreground">{e.stream ? "流式" : "非流式"}</td>
                      <td className="px-4 py-2.5 text-right tabular-nums">{e.prompt_tokens.toLocaleString()}</td>
                      <td className="px-4 py-2.5 text-right tabular-nums">{e.completion_tokens.toLocaleString()}</td>
                      <td className="px-4 py-2.5 text-right font-medium tabular-nums">
                        {e.total_tokens.toLocaleString()}
                      </td>
                      <Tooltip
                        content={`缓存读取 ${e.cache_read_tokens.toLocaleString()} tokens · 缓存写入 ${e.cache_write_tokens.toLocaleString()} tokens`}
                      >
                        <td className="px-4 py-2.5 text-right text-xs tabular-nums">
                          {e.cache_read_tokens || e.cache_write_tokens ? (
                            `${fmtCompact(e.cache_read_tokens)} / ${fmtCompact(e.cache_write_tokens)}`
                          ) : (
                            <span className="text-muted-foreground">—</span>
                          )}
                        </td>
                      </Tooltip>
                      <Tooltip
                        content={
                          e.priced
                            ? `输入 ${fmtNanoUSD(e.input_cost_nano)} · 输出 ${fmtNanoUSD(e.output_cost_nano)} · 缓存读 ${fmtNanoUSD(e.cache_read_cost_nano)} · 缓存写 ${fmtNanoUSD(e.cache_write_cost_nano)}`
                            : "该模型请求时未配置价格"
                        }
                      >
                        <td className="px-4 py-2.5 text-right text-xs tabular-nums">
                          {e.priced ? fmtNanoUSD(e.total_cost_nano) : <span className="text-muted-foreground">—</span>}
                        </td>
                      </Tooltip>
                      <td className="px-4 py-2.5">
                        <Badge variant={e.status < 400 ? "success" : "destructive"} className="tabular-nums">
                          {e.status}
                        </Badge>
                      </td>
                      <td className="px-4 py-2.5 text-right text-xs tabular-nums">
                        {e.stream && e.ttfb_ms ? `${e.ttfb_ms}ms` : "—"}
                      </td>
                      <td className="px-4 py-2.5 text-right text-xs tabular-nums">
                        {e.latency_ms ? `${e.latency_ms}ms` : "—"}
                      </td>
                    </tr>
                  </Tooltip>
                ))}
                {events.events.length === 0 && (
                  <tr>
                    <td colSpan={13} className="px-4 py-8 text-center text-sm text-muted-foreground">
                      该时间范围内没有明细记录。
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
          {events.total > pageSize && (
            <div className="flex flex-wrap items-center justify-between gap-3 text-xs text-muted-foreground">
              <span>共 {events.total.toLocaleString()} 条</span>
              <div className="flex items-center gap-2">
                <Select
                  value={String(pageSize)}
                  onValueChange={(v) => {
                    setPageSize(Number(v) as PageSize);
                    setOffset(0);
                  }}
                  options={PAGE_SIZES.map((n) => ({ value: String(n), label: `每页 ${n} 条` }))}
                  side="top"
                  className="h-8 w-28 text-xs"
                  aria-label="每页条数"
                />
                <Button
                  variant="outline"
                  size="sm"
                  disabled={offset === 0}
                  onClick={() => setOffset(Math.max(0, offset - pageSize))}
                >
                  上一页
                </Button>
                <span className="tabular-nums">
                  第 {Math.floor(offset / pageSize) + 1} / {Math.ceil(events.total / pageSize)} 页
                </span>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={offset + pageSize >= events.total}
                  onClick={() => setOffset(offset + pageSize)}
                >
                  下一页
                </Button>
              </div>
            </div>
          )}
        </>
      ) : (
        <p className="py-6 text-center text-sm text-muted-foreground">加载中…</p>
      )}
    </div>
  );
}
