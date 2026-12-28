import { FilterX } from "lucide-react";
import { useEffect, useMemo, useState } from "react";

import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import type { APIKeyRec, ProviderRec } from "@/lib/types";

export interface UsageFilterValues {
  provider: string;
  model: string;
  host: string;
  traceId: string;
  key: string;
}

export const EMPTY_USAGE_FILTER: UsageFilterValues = {
  provider: "",
  model: "",
  host: "",
  traceId: "",
  key: "",
};

export function hasUsageFilter(f: UsageFilterValues): boolean {
  return f.provider !== "" || f.model !== "" || f.host !== "" || f.traceId !== "" || f.key !== "";
}

function isHostLiteral(value: string): boolean {
  const parts = value.split(".");
  if (parts.length === 4) {
    return parts.every((part) => /^\d{1,3}$/.test(part) && Number(part) <= 255);
  }
  if (!value.includes(":")) return false;
  try {
    new URL(`http://[${value}]`);
    return true;
  } catch {
    return false;
  }
}

export function UsageFilterBar({
  providers,
  keys,
  value,
  onChange,
}: {
  providers: ProviderRec[];
  keys: APIKeyRec[];
  value: UsageFilterValues;
  onChange: (v: UsageFilterValues) => void;
}) {
  const [queryDraft, setQueryDraft] = useState(value.host || value.traceId);
  useEffect(() => setQueryDraft(value.host || value.traceId), [value.host, value.traceId]);

  const modelOptions = useMemo(() => {
    const set = new Set<string>();
    for (const p of providers) for (const m of p.models) set.add(m);
    return [...set].sort();
  }, [providers]);

  const commitQuery = () => {
    const q = queryDraft.trim();
    const host = q && isHostLiteral(q) ? q : "";
    const traceId = q && !host ? q : "";
    if (host === value.host && traceId === value.traceId) return;
    onChange({ ...value, host, traceId });
  };

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Select
        value={value.provider}
        onValueChange={(v) => onChange({ ...value, provider: v })}
        options={[{ value: "", label: "全部供应商" }, ...providers.map((p) => ({ value: p.name, label: p.name }))]}
        className="h-8 w-40 text-xs"
        aria-label="按供应商过滤"
      />
      <Select
        value={value.model}
        onValueChange={(v) => onChange({ ...value, model: v })}
        options={[{ value: "", label: "全部模型" }, ...modelOptions.map((m) => ({ value: m, label: m }))]}
        className="h-8 w-40 text-xs"
        aria-label="按模型过滤"
      />
      <Select
        value={value.key}
        onValueChange={(v) => onChange({ ...value, key: v })}
        options={[
          { value: "", label: "全部 Key" },
          ...keys.map((k) => ({ value: String(k.id), label: k.name || `#${k.id}` })),
        ]}
        className="h-8 w-40 text-xs"
        aria-label="按 Key 过滤"
      />
      <Input
        value={queryDraft}
        onChange={(e) => setQueryDraft(e.target.value)}
        onBlur={commitQuery}
        onKeyDown={(e) => {
          if (e.key === "Enter") commitQuery();
        }}
        placeholder="host IP 或 trace_id"
        className="h-8 w-48 text-xs"
        aria-label="按 host 或 trace_id 过滤"
      />
      {hasUsageFilter(value) && (
        <button
          type="button"
          onClick={() => onChange(EMPTY_USAGE_FILTER)}
          className="flex items-center gap-1 rounded-sm px-2 py-1 text-xs text-muted-foreground transition-colors hover:text-destructive"
        >
          <FilterX className="size-3.5" />
          清除
        </button>
      )}
    </div>
  );
}
