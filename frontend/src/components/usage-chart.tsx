import { type MouseEvent as ReactMouseEvent, useEffect, useRef, useState } from "react";

import type { UsageByModel } from "@/lib/types";

const MAX_BARS = 60;
const MAX_MODELS = 7;
const OTHER_KEY = "\0other";
export const MODEL_COLORS = [
  "var(--chart-1)",
  "var(--chart-2)",
  "var(--chart-3)",
  "var(--chart-4)",
  "var(--chart-5)",
  "var(--chart-6)",
  "var(--chart-7)",
];
export const OTHER_COLOR = "var(--chart-other)";

export function stableColorMap(models: string[]): Map<string, string> {
  const map = new Map<string, string>();
  if (models.length === 0 || models.length > MODEL_COLORS.length) return map;
  const used = new Set<number>();
  for (const model of [...models].sort()) {
    let h = 0;
    for (let i = 0; i < model.length; i++) h = (h * 31 + model.charCodeAt(i)) | 0;
    let idx = Math.abs(h) % MODEL_COLORS.length;
    while (used.has(idx)) idx = (idx + 1) % MODEL_COLORS.length;
    used.add(idx);
    map.set(model, MODEL_COLORS[idx]);
  }
  return map;
}

export type UsageMetric = "tokens" | "requests";

export interface UsageChartPoint {
  id: string;
  axis: string;
  title: string;
  total_tokens: number;
  requests: number;
  models: UsageByModel[];
}

function compact(n: number): string {
  if (n >= 1_000_000) return (n / 1_000_000).toFixed(1).replace(/\.0$/, "") + "M";
  if (n >= 1_000) return (n / 1_000).toFixed(1).replace(/\.0$/, "") + "k";
  return String(Math.round(n));
}

function niceStep(raw: number): number {
  const exp = 10 ** Math.floor(Math.log10(raw));
  const f = raw / exp;
  const nf = f <= 1 ? 1 : f <= 2 ? 2 : f <= 5 ? 5 : 10;
  return nf * exp;
}

const METRIC_UNIT: Record<UsageMetric, string> = {
  tokens: "tokens",
  requests: "次请求",
};

interface Series {
  key: string;
  name: string;
  color: string;
  value: number;
}

export function UsageChart({
  data,
  metric,
  modelColors,
  activeModel,
}: {
  data: UsageChartPoint[];
  metric: UsageMetric;
  modelColors?: Map<string, string>;
  activeModel?: string | null;
}) {
  const unit = METRIC_UNIT[metric];
  const valueOfModel = (m: UsageByModel) => (metric === "tokens" ? m.total_tokens : m.requests);
  const valueOfPoint = (d: UsageChartPoint) => (metric === "tokens" ? d.total_tokens : d.requests);

  const wrapRef = useRef<HTMLDivElement>(null);
  const [tip, setTip] = useState<{ idx: number; x: number; y: number; below: boolean } | null>(null);
  const updateTip = (e: ReactMouseEvent<SVGRectElement>, idx: number) => {
    const rect = wrapRef.current?.getBoundingClientRect();
    if (!rect) return;
    const x = e.clientX - rect.left;
    const y = e.clientY - rect.top;
    const half = Math.min(120, rect.width / 2);
    setTip({
      idx,
      x: Math.min(Math.max(x, half), Math.max(half, rect.width - half)),
      y,
      below: y < 140,
    });
  };

  const tipVisible = tip !== null;
  useEffect(() => {
    if (!tipVisible) return;
    const clear = () => setTip(null);
    const onPointerMove = (e: PointerEvent) => {
      const rect = wrapRef.current?.getBoundingClientRect();
      if (!rect) return;
      if (e.clientX < rect.left || e.clientX > rect.right || e.clientY < rect.top || e.clientY > rect.bottom) {
        setTip(null);
      }
    };
    window.addEventListener("pointermove", onPointerMove, true);
    window.addEventListener("blur", clear);
    document.addEventListener("mouseleave", clear);
    window.addEventListener("scroll", clear, true);
    return () => {
      window.removeEventListener("pointermove", onPointerMove, true);
      window.removeEventListener("blur", clear);
      document.removeEventListener("mouseleave", clear);
      window.removeEventListener("scroll", clear, true);
    };
  }, [tipVisible]);

  if (data.length === 0) {
    return <p className="py-10 text-center text-sm text-muted-foreground">该时间范围内没有用量记录。</p>;
  }
  const maxVal = Math.max(...data.map(valueOfPoint));
  if (maxVal <= 0) {
    return (
      <p className="py-10 text-center text-sm text-muted-foreground">
        {metric === "tokens" ? "该时间范围内没有 tokens 消耗。" : "该时间范围内没有请求记录。"}
      </p>
    );
  }

  const totalsByModel = new Map<string, number>();
  for (const p of data) {
    for (const m of p.models ?? []) {
      totalsByModel.set(m.model, (totalsByModel.get(m.model) ?? 0) + valueOfModel(m));
    }
  }
  const rankedModels = [...totalsByModel.entries()]
    .filter(([, v]) => v > 0)
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
  const topModels = rankedModels.slice(0, MAX_MODELS);
  const topSet = new Set(topModels.map(([model]) => model));
  const restModels = rankedModels.slice(MAX_MODELS);
  const series: Series[] = topModels.map(([model, value], i) => ({
    key: model,
    name: model || "未知模型",
    color: modelColors?.get(model) ?? MODEL_COLORS[i],
    value,
  }));
  if (restModels.length > 0) {
    series.push({
      key: OTHER_KEY,
      name: `其他 (${restModels.length})`,
      color: OTHER_COLOR,
      value: restModels.reduce((sum, [, v]) => sum + v, 0),
    });
  }

  const points: UsageChartPoint[] = [];
  if (data.length <= MAX_BARS) {
    points.push(...data);
  } else {
    const per = Math.ceil(data.length / MAX_BARS);
    for (let i = 0; i < data.length; i += per) {
      const chunk = data.slice(i, i + per);
      const last = chunk[chunk.length - 1];
      const modelAcc = new Map<string, { total_tokens: number; requests: number }>();
      for (const p of chunk) {
        for (const m of p.models ?? []) {
          const cur = modelAcc.get(m.model) ?? { total_tokens: 0, requests: 0 };
          cur.total_tokens += m.total_tokens;
          cur.requests += m.requests;
          modelAcc.set(m.model, cur);
        }
      }
      points.push({
        id: chunk[0].id,
        axis: chunk[0].axis,
        title: chunk.length > 1 ? `${chunk[0].title} ~ ${last.title}` : chunk[0].title,
        total_tokens: Math.round(chunk.reduce((s, d) => s + d.total_tokens, 0) / chunk.length),
        requests: Math.round(chunk.reduce((s, d) => s + d.requests, 0) / chunk.length),
        models: [...modelAcc].map(([model, v]) => ({
          model,
          total_tokens: Math.round(v.total_tokens / chunk.length),
          requests: Math.round(v.requests / chunk.length),
        })),
      });
    }
  }

  const bars = points.map((p) => {
    const byModel = new Map<string, number>();
    let other = 0;
    for (const m of p.models ?? []) {
      const v = valueOfModel(m);
      if (!(v > 0)) continue;
      if (topSet.has(m.model)) byModel.set(m.model, (byModel.get(m.model) ?? 0) + v);
      else other += v;
    }
    return series.map((s) => ({
      ...s,
      value: s.key === OTHER_KEY ? other : (byModel.get(s.key) ?? 0),
    }));
  });

  const pointMax = Math.max(1, ...bars.map((parts) => parts.reduce((s, p) => s + p.value, 0)));
  const tickStep = Math.max(1, niceStep(pointMax / 4));
  const axisMax = tickStep * 4;
  const ticks = [0, 1, 2, 3, 4].map((i) => i * tickStep);
  const W = 720;
  const H = 220;
  const padY = 22;
  const padL = 36;
  const padR = 6;
  const innerW = W - padL - padR;
  const innerH = H - 30 - padY;
  const step = innerW / points.length;
  const barW = Math.max(1.5, Math.min(step * 0.62, 28));

  const labelEvery = Math.max(1, Math.ceil((90 / innerW) * points.length));
  const labelIdx = new Set<number>();
  points.forEach((_, i) => {
    if (i === 0 || i === points.length - 1 || i % labelEvery === 0) labelIdx.add(i);
  });
  const valueIdx = points.length <= 31 ? new Set(points.map((_, i) => i)) : labelIdx;

  const activeKey = activeModel && series.some((s) => s.key === activeModel) ? activeModel : null;

  const tipIdx = tip && tip.idx < points.length ? tip.idx : null;
  const tipPoint = tipIdx != null ? points[tipIdx] : null;
  const tipParts = tipIdx != null ? bars[tipIdx] : null;
  const tipTotal = tipParts ? tipParts.reduce((s, part) => s + part.value, 0) : 0;
  const tipRows = tipParts ? [...tipParts].filter((part) => part.value > 0).sort((a, b) => b.value - a.value) : [];

  return (
    <div ref={wrapRef} className="relative" onMouseLeave={() => setTip(null)}>
      <svg
        viewBox={`0 0 ${W} ${H}`}
        className="w-full"
        role="img"
        aria-label={`每日 ${unit} 按模型堆叠趋势图`}
        onMouseLeave={() => setTip(null)}
      >
        {ticks.map((tick) => {
          const y = padY + innerH - (tick / axisMax) * innerH;
          return (
            <g key={tick}>
              <line
                x1={padL}
                y1={y}
                x2={W - padR}
                y2={y}
                className="stroke-border"
                strokeWidth={0.7}
                strokeDasharray="3 3"
              />
              <text x={padL - 4} y={y + 3} textAnchor="end" className="fill-muted-foreground" fontSize={9}>
                {compact(tick)}
              </text>
            </g>
          );
        })}

        {points.map((p, i) => {
          const parts = bars[i];
          const total = parts.reduce((s, part) => s + part.value, 0);
          const x = padL + i * step + (step - barW) / 2;
          let acc = 0;
          const topY = padY + innerH - (total / axisMax) * innerH;
          return (
            <g key={p.id}>
              {parts.map((part) => {
                if (!(part.value > 0)) return null;
                const y0 = padY + innerH - (acc / axisMax) * innerH;
                acc += part.value;
                const y1 = padY + innerH - (acc / axisMax) * innerH;
                const isActive = activeKey != null && part.key === activeKey;
                const dim = activeKey != null && !isActive;
                return (
                  <rect
                    key={part.key}
                    x={x}
                    y={y1}
                    width={barW}
                    height={Math.max(0.5, y0 - y1)}
                    rx={1}
                    className="transition-opacity duration-150"
                    style={{
                      fill: part.color,
                      opacity: dim ? 0.15 : 1,
                      stroke: isActive ? "var(--foreground)" : "none",
                      strokeWidth: isActive ? 1.2 : 0,
                    }}
                  />
                );
              })}
              {total > 0 && valueIdx.has(i) && (
                <text
                  x={x + barW / 2}
                  y={topY - 3}
                  textAnchor="middle"
                  className="fill-muted-foreground"
                  fontSize={8.5}
                >
                  {compact(total)}
                </text>
              )}
              {labelIdx.has(i) && (
                <text
                  x={padL + i * step + step / 2}
                  y={H - 10}
                  textAnchor="middle"
                  className="fill-muted-foreground"
                  fontSize={10}
                >
                  {p.axis}
                </text>
              )}
              {total > 0 && (
                <rect
                  x={x}
                  y={topY}
                  width={barW}
                  height={Math.max(1, padY + innerH - topY)}
                  fill="transparent"
                  onMouseEnter={(e) => updateTip(e, i)}
                  onMouseMove={(e) => updateTip(e, i)}
                  onMouseLeave={() => setTip(null)}
                />
              )}
            </g>
          );
        })}
      </svg>
      {tip && tipPoint && (
        <div
          className="pointer-events-none absolute z-20 w-max max-w-[240px] rounded-md border bg-popover px-3 py-2 text-xs text-popover-foreground shadow-md"
          style={{
            left: tip.x,
            top: tip.y,
            transform: tip.below ? "translate(-50%, 12px)" : "translate(-50%, calc(-100% - 12px))",
          }}
        >
          <div className="font-medium">{tipPoint.title}</div>
          <div className="mt-1 text-muted-foreground">
            合计 <span className="font-medium text-popover-foreground tabular-nums">{tipTotal.toLocaleString()}</span>{" "}
            {unit}
          </div>
          {tipRows.length > 0 ? (
            <div className="mt-1.5 space-y-1 border-t pt-1.5">
              {tipRows.map((part) => (
                <div key={part.key} className="flex items-center justify-between gap-3">
                  <span className="flex min-w-0 items-center gap-1.5">
                    <span className="size-2 shrink-0 rounded-sm" style={{ background: part.color }} />
                    <span className="truncate font-mono">{part.name}</span>
                  </span>
                  <span className="shrink-0 tabular-nums">{part.value.toLocaleString()}</span>
                </div>
              ))}
            </div>
          ) : (
            <div className="mt-1 text-muted-foreground">该时段无用量</div>
          )}
        </div>
      )}
    </div>
  );
}
