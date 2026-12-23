import { ChevronDown, ChevronUp, CircleAlert, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";

import { DateRangePicker } from "@/components/date-range-picker";
import { Button } from "@/components/ui/button";
import {
  MODEL_COLORS,
  OTHER_COLOR,
  stableColorMap,
  UsageChart,
  type UsageChartPoint,
  type UsageMetric,
} from "@/components/usage-chart";
import { EMPTY_USAGE_FILTER, UsageFilterBar, type UsageFilterValues } from "@/components/usage-filter";
import { api } from "@/lib/api";
import type { APIKeyRec, ProviderRec, UsageByModelTotal, UsageSummary } from "@/lib/types";
import { cn, dayStartMs, fmtCompact, fmtDate, fmtNanoUSD } from "@/lib/utils";

type RangeKey = "1" | "7" | "30" | "custom";

const PRESETS: [RangeKey, string][] = [
  ["1", "今天"],
  ["7", "7 天"],
  ["30", "30 天"],
];

const MODEL_PREVIEW_ROWS = 6;

const CHART_METRICS: [UsageMetric, string][] = [
  ["tokens", "tokens"],
  ["requests", "请求次数"],
];

export function UsageStats({
  gatewayKey,
  providers,
  keys,
}: {
  gatewayKey: string;
  providers: ProviderRec[];
  keys: APIKeyRec[];
}) {
  const [usage, setUsage] = useState<UsageSummary | null>(null);
  const [range, setRange] = useState<RangeKey>("7");
  const [metric, setMetric] = useState<UsageMetric>("tokens");
  const [from, setFrom] = useState(() => fmtDate(new Date(Date.now() - 6 * 86400000)));
  const [to, setTo] = useState(() => fmtDate(new Date()));
  const [filter, setFilter] = useState<UsageFilterValues>(EMPTY_USAGE_FILTER);
  const [error, setError] = useState("");
  const [refreshing, setRefreshing] = useState(false);
  const [hoveredModel, setHoveredModel] = useState<string | null>(null);
  const activeModel = hoveredModel;
  const [modelsExpanded, setModelsExpanded] = useState(false);

  const window = useMemo(() => {
    const f = dayStartMs(from);
    const t = dayStartMs(to) + 86400000;
    return {
      from: f,
      to: t,
      valid: dayStartMs(from) <= dayStartMs(to),
      singleDay: from === to,
    };
  }, [from, to]);

  const load = useCallback(async () => {
    if (!window.valid) return;
    try {
      const params = new URLSearchParams({
        from: String(window.from),
        to: String(window.to),
      });
      if (window.singleDay) params.set("bucket", "hour");
      if (filter.provider) params.set("provider", filter.provider);
      if (filter.model) params.set("model", filter.model);
      if (filter.host) params.set("host", filter.host);
      if (filter.key) params.set("key_id", filter.key);
      const data = await api<UsageSummary>(`/admin/usage/summary?${params}`, gatewayKey);
      setUsage(data);
      setError("");
    } catch (e) {
      setError(String(e));
    }
  }, [gatewayKey, window, filter]);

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
  };

  const modelColors = useMemo(() => {
    const rows = usage?.per_model ?? [];
    const stable = stableColorMap(rows.map((m) => m.model));
    if (stable.size > 0) return stable;
    const value = (m: UsageByModelTotal) => (metric === "tokens" ? m.total_tokens : m.requests);
    const ranked = [...rows].sort((a, b) => value(b) - value(a) || a.model.localeCompare(b.model));
    const map = new Map<string, string>();
    ranked.forEach((m, i) => {
      map.set(m.model, i < MODEL_COLORS.length ? MODEL_COLORS[i] : OTHER_COLOR);
    });
    return map;
  }, [usage, metric]);

  const chartPoints = useMemo<UsageChartPoint[]>(() => {
    if (!usage) return [];
    if (!window.singleDay) {
      return (usage.per_day ?? []).map((d) => ({
        id: d.day,
        axis: d.day.slice(5),
        title: d.day,
        total_tokens: d.total_tokens,
        requests: d.requests,
        models: d.models ?? [],
      }));
    }
    const isToday = from === fmtDate(new Date());
    const lastHour = isToday ? new Date().getHours() : 23;
    const byHour = new Map((usage.per_hour ?? []).map((h) => [h.hour, h]));
    const points: UsageChartPoint[] = [];
    for (let h = 0; h <= lastHour; h++) {
      const b = byHour.get(h);
      const hh = String(h).padStart(2, "0");
      const next = String(h + 1).padStart(2, "0");
      points.push({
        id: `${from} ${hh}`,
        axis: `${hh}:00`,
        title: `${from} ${hh}:00-${next}:00`,
        total_tokens: b?.total_tokens ?? 0,
        requests: b?.requests ?? 0,
        models: b?.models ?? [],
      });
    }
    return points;
  }, [usage, window.singleDay, from]);

  const perModel = usage?.per_model ?? [];
  const visibleModels = modelsExpanded ? perModel : perModel.slice(0, MODEL_PREVIEW_ROWS);

  const pctOfTotal = (v: number) =>
    usage && usage.total_tokens > 0 ? `${((v / usage.total_tokens) * 100).toFixed(1)}%` : "0%";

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
            }}
          />
          <Button
            variant="outline"
            size="icon-sm"
            aria-label="刷新统计"
            disabled={refreshing}
            onClick={() => void refresh()}
          >
            <RefreshCw className={cn("size-3.5 [animation-duration:600ms]", refreshing && "animate-spin")} />
          </Button>
        </div>
      </div>

      <UsageFilterBar providers={providers} keys={keys} value={filter} onChange={setFilter} />

      {error && (
        <div className="flex items-center gap-2 rounded-md border border-destructive/30 bg-destructive/8 px-3 py-2 text-xs text-destructive">
          <CircleAlert className="size-3.5 shrink-0" />
          <span className="break-all">{error}</span>
        </div>
      )}

      {usage ? (
        <>
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-5">
            <div className="group relative rounded-lg border bg-muted/40 p-3.5">
              <p className="text-xs text-muted-foreground">总 tokens</p>
              <p className="mt-1 text-xl font-semibold tabular-nums">{fmtCompact(usage.total_tokens)}</p>
              <p className="mt-1 text-[11px] text-muted-foreground tabular-nums">
                输入 {fmtCompact(usage.prompt_tokens)} · 输出 {fmtCompact(usage.completion_tokens)}
              </p>
              <div className="absolute top-full left-0 z-30 hidden w-64 pt-2 group-hover:block">
                <div className="rounded-md border bg-popover p-3 text-xs text-popover-foreground shadow-md">
                  <div className="font-medium">总 tokens 明细</div>
                  <div className="mt-0.5 text-[11px] text-muted-foreground">
                    {from} ~ {to}
                  </div>
                  <div className="mt-2 space-y-1.5 border-t pt-2">
                    <div className="flex items-center justify-between gap-4">
                      <span>总 tokens</span>
                      <span className="font-medium tabular-nums">{usage.total_tokens.toLocaleString()}</span>
                    </div>
                    <div className="flex items-center justify-between gap-4">
                      <span className="text-muted-foreground">输入 tokens</span>
                      <span className="tabular-nums">
                        {usage.prompt_tokens.toLocaleString()}
                        <span className="ml-1.5 text-muted-foreground">({pctOfTotal(usage.prompt_tokens)})</span>
                      </span>
                    </div>
                    <div className="flex items-center justify-between gap-4">
                      <span className="text-muted-foreground">输出 tokens</span>
                      <span className="tabular-nums">
                        {usage.completion_tokens.toLocaleString()}
                        <span className="ml-1.5 text-muted-foreground">({pctOfTotal(usage.completion_tokens)})</span>
                      </span>
                    </div>
                    <div className="flex items-center justify-between gap-4">
                      <span className="text-muted-foreground">缓存读取 tokens</span>
                      <span className="tabular-nums">{usage.cache_read_tokens.toLocaleString()}</span>
                    </div>
                    <div className="flex items-center justify-between gap-4">
                      <span className="text-muted-foreground">缓存写入 tokens</span>
                      <span className="tabular-nums">{usage.cache_write_tokens.toLocaleString()}</span>
                    </div>
                  </div>
                </div>
              </div>
            </div>
            <div className="group relative rounded-lg border bg-muted/40 p-3.5">
              <p className="text-xs text-muted-foreground">总费用</p>
              <p className="mt-1 text-xl font-semibold tabular-nums">{fmtNanoUSD(usage.cost_nano)}</p>
              <p className="mt-1 text-[11px] text-muted-foreground tabular-nums">
                {usage.unpriced_requests > 0
                  ? `含 ${usage.unpriced_requests.toLocaleString()} 次未定价请求`
                  : "按请求时价格快照累计"}
              </p>
              <div className="absolute top-full left-0 z-30 hidden w-64 pt-2 group-hover:block">
                <div className="rounded-md border bg-popover p-3 text-xs text-popover-foreground shadow-md">
                  <div className="font-medium">费用明细（USD）</div>
                  <div className="mt-0.5 text-[11px] text-muted-foreground">
                    {from} ~ {to}
                  </div>
                  <div className="mt-2 space-y-1.5 border-t pt-2">
                    <div className="flex items-center justify-between gap-4">
                      <span className="text-muted-foreground">输入</span>
                      <span className="tabular-nums">{fmtNanoUSD(usage.input_cost_nano)}</span>
                    </div>
                    <div className="flex items-center justify-between gap-4">
                      <span className="text-muted-foreground">输出</span>
                      <span className="tabular-nums">{fmtNanoUSD(usage.output_cost_nano)}</span>
                    </div>
                    <div className="flex items-center justify-between gap-4">
                      <span className="text-muted-foreground">缓存读取</span>
                      <span className="tabular-nums">{fmtNanoUSD(usage.cache_read_cost_nano)}</span>
                    </div>
                    <div className="flex items-center justify-between gap-4">
                      <span className="text-muted-foreground">缓存写入</span>
                      <span className="tabular-nums">{fmtNanoUSD(usage.cache_write_cost_nano)}</span>
                    </div>
                    <div className="flex items-center justify-between gap-4 border-t pt-1.5">
                      <span>总费用</span>
                      <span className="font-medium tabular-nums">{fmtNanoUSD(usage.cost_nano)}</span>
                    </div>
                    {usage.unpriced_requests > 0 && (
                      <div className="flex items-center justify-between gap-4">
                        <span className="text-muted-foreground">未定价请求</span>
                        <span className="tabular-nums">{usage.unpriced_requests.toLocaleString()} 次</span>
                      </div>
                    )}
                  </div>
                </div>
              </div>
            </div>
            <div className="rounded-lg border bg-muted/40 p-3.5">
              <p className="text-xs text-muted-foreground">请求数</p>
              <p className="mt-1 text-xl font-semibold tabular-nums">{fmtCompact(usage.requests)}</p>
              <p className="mt-1 text-[11px] text-muted-foreground tabular-nums">
                {usage.requests === 0 ? (
                  "无请求"
                ) : usage.failures > 0 ? (
                  <>
                    <span className="text-destructive">失败 {fmtCompact(usage.failures)} 次</span>
                    {` · ${((usage.failures / usage.requests) * 100).toFixed(1)}% 失败率`}
                  </>
                ) : (
                  "无失败"
                )}
              </p>
            </div>
            <div className="rounded-lg border bg-muted/40 p-3.5">
              <p className="text-xs text-muted-foreground">平均耗时</p>
              <p className="mt-1 text-xl font-semibold tabular-nums">
                {usage.avg_latency_ms ? `${usage.avg_latency_ms}ms` : "—"}
              </p>
              <p className="mt-1 text-[11px] text-muted-foreground">响应完成总时长</p>
            </div>
            <div className="rounded-lg border bg-muted/40 p-3.5">
              <p className="text-xs text-muted-foreground">平均首字延迟</p>
              <p className="mt-1 text-xl font-semibold tabular-nums">
                {usage.avg_ttfb_ms ? `${usage.avg_ttfb_ms}ms` : "—"}
              </p>
              <p className="mt-1 text-[11px] text-muted-foreground">流式首 token 时间</p>
            </div>
          </div>

          <div className="rounded-lg border p-4">
            <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
              <h3 className="text-sm font-semibold">每日用量</h3>
              <div className="flex items-center gap-3">
                <span className="text-xs text-muted-foreground">
                  {window.singleDay ? "按小时" : "按天"} · 按模型堆叠
                </span>
                <div className="flex rounded-md border p-0.5">
                  {CHART_METRICS.map(([value, label]) => (
                    <button
                      key={value}
                      type="button"
                      onClick={() => setMetric(value)}
                      className={cn(
                        "rounded-sm px-2.5 py-1 text-xs font-medium transition-colors",
                        metric === value ? "bg-accent text-foreground" : "text-muted-foreground hover:text-foreground",
                      )}
                    >
                      {label}
                    </button>
                  ))}
                </div>
              </div>
            </div>
            <UsageChart data={chartPoints} metric={metric} modelColors={modelColors} activeModel={activeModel} />
          </div>

          <div className="rounded-lg border">
            <div className="thin-scrollbar overflow-x-auto">
              <table className="w-full text-left text-sm">
                <thead>
                  <tr className="border-b bg-muted/40 text-xs text-muted-foreground">
                    <th className="px-4 py-2.5 font-medium whitespace-nowrap">模型</th>
                    <th className="px-4 py-2.5 font-medium whitespace-nowrap">供应商</th>
                    <th className="px-4 py-2.5 text-right font-medium whitespace-nowrap">请求数</th>
                    <th className="px-4 py-2.5 text-right font-medium whitespace-nowrap">失败</th>
                    <th className="px-4 py-2.5 text-right font-medium whitespace-nowrap">输入 tokens</th>
                    <th className="px-4 py-2.5 text-right font-medium whitespace-nowrap">输出 tokens</th>
                    <th className="px-4 py-2.5 text-right font-medium whitespace-nowrap">总 tokens</th>
                    <th className="px-4 py-2.5 text-right font-medium whitespace-nowrap">费用</th>
                  </tr>
                </thead>
                <tbody>
                  {visibleModels.map((m) => {
                    const active = activeModel === m.model;
                    return (
                      <tr
                        key={`${m.provider}\0${m.model}`}
                        onMouseEnter={() => setHoveredModel(m.model)}
                        onMouseLeave={() => setHoveredModel((h) => (h === m.model ? null : h))}
                        className={cn(
                          "border-b transition-colors last:border-b-0 hover:bg-muted/40",
                          active && "bg-accent",
                        )}
                      >
                        <td
                          className={cn(
                            "px-4 py-2.5 whitespace-nowrap",
                            active && "shadow-[inset_2px_0_0_var(--brand)]",
                          )}
                        >
                          <span className="flex items-center gap-2">
                            <span
                              className="size-2.5 shrink-0 rounded-sm"
                              style={{ background: modelColors.get(m.model) ?? OTHER_COLOR }}
                            />
                            <span className="font-mono text-xs">{m.model || "未知模型"}</span>
                          </span>
                        </td>
                        <td className="px-4 py-2.5 font-mono text-xs whitespace-nowrap text-muted-foreground">
                          {m.provider || "—"}
                        </td>
                        <td
                          className="px-4 py-2.5 text-right tabular-nums"
                          title={`${m.requests.toLocaleString()} 次请求`}
                        >
                          {fmtCompact(m.requests)}
                        </td>
                        <td
                          className={cn("px-4 py-2.5 text-right tabular-nums", m.failures > 0 && "text-destructive")}
                          title={`${m.failures.toLocaleString()} 次失败`}
                        >
                          {fmtCompact(m.failures)}
                        </td>
                        <td
                          className="px-4 py-2.5 text-right tabular-nums"
                          title={`${m.prompt_tokens.toLocaleString()} tokens（缓存读取 ${m.cache_read_tokens.toLocaleString()} · 缓存写入 ${m.cache_write_tokens.toLocaleString()}）`}
                        >
                          {fmtCompact(m.prompt_tokens)}
                        </td>
                        <td
                          className="px-4 py-2.5 text-right tabular-nums"
                          title={`${m.completion_tokens.toLocaleString()} tokens`}
                        >
                          {fmtCompact(m.completion_tokens)}
                        </td>
                        <td
                          className="px-4 py-2.5 text-right font-medium tabular-nums"
                          title={`${m.total_tokens.toLocaleString()} tokens`}
                        >
                          {fmtCompact(m.total_tokens)}
                        </td>
                        <td
                          className="px-4 py-2.5 text-right tabular-nums"
                          title={
                            m.unpriced_requests >= m.requests
                              ? "该模型未配置价格"
                              : m.unpriced_requests > 0
                                ? `含 ${m.unpriced_requests.toLocaleString()} 次未定价请求`
                                : "按请求时价格快照累计"
                          }
                        >
                          {m.unpriced_requests >= m.requests ? (
                            <span className="text-muted-foreground">—</span>
                          ) : (
                            fmtNanoUSD(m.cost_nano)
                          )}
                        </td>
                      </tr>
                    );
                  })}
                  {perModel.length === 0 && (
                    <tr>
                      <td colSpan={8} className="px-4 py-8 text-center text-sm text-muted-foreground">
                        该时间范围内没有用量记录。
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>
            {perModel.length > MODEL_PREVIEW_ROWS && (
              <div className="flex items-center justify-center gap-2 border-t px-4 py-2">
                <span className="text-xs text-muted-foreground">
                  {modelsExpanded
                    ? `共 ${perModel.length} 个模型`
                    : `仅显示前 ${MODEL_PREVIEW_ROWS} 个，共 ${perModel.length} 个模型`}
                </span>
                <Button
                  variant="ghost"
                  size="sm"
                  className="h-7 px-2 text-xs"
                  onClick={() => setModelsExpanded((v) => !v)}
                >
                  {modelsExpanded ? (
                    <>
                      收起 <ChevronUp className="size-3.5" />
                    </>
                  ) : (
                    <>
                      展开全部 <ChevronDown className="size-3.5" />
                    </>
                  )}
                </Button>
              </div>
            )}
          </div>
        </>
      ) : (
        <p className="py-6 text-center text-sm text-muted-foreground">加载中…</p>
      )}
    </div>
  );
}
