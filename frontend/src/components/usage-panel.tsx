import { BarChart3, ListChecks } from "lucide-react";
import { useState } from "react";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { UsageEvents } from "@/components/usage-events";
import { UsageStats } from "@/components/usage-stats";
import type { APIKeyRec, ProviderRec } from "@/lib/types";
import { cn } from "@/lib/utils";

type SubTab = "stats" | "events";

const SUB_TABS: [SubTab, string, typeof BarChart3][] = [
  ["stats", "统计", BarChart3],
  ["events", "明细", ListChecks],
];

export function UsagePanel({
  gatewayKey,
  providers,
  keys,
}: {
  gatewayKey: string;
  providers: ProviderRec[];
  keys: APIKeyRec[];
}) {
  const [sub, setSub] = useState<SubTab>("stats");

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <CardTitle>用量</CardTitle>
            <CardDescription>token 消耗与请求情况（含失败请求，按请求完成时间聚合）。</CardDescription>
          </div>
          <div className="flex rounded-md border p-0.5">
            {SUB_TABS.map(([value, label, Icon]) => (
              <button
                key={value}
                type="button"
                onClick={() => setSub(value)}
                className={cn(
                  "flex items-center gap-1.5 rounded-sm px-3 py-1 text-xs font-medium transition-colors",
                  sub === value ? "bg-accent text-foreground" : "text-muted-foreground hover:text-foreground",
                )}
              >
                <Icon className="size-3.5" />
                {label}
              </button>
            ))}
          </div>
        </div>
      </CardHeader>
      <CardContent>
        {sub === "stats" ? (
          <UsageStats gatewayKey={gatewayKey} providers={providers} keys={keys} />
        ) : (
          <UsageEvents gatewayKey={gatewayKey} providers={providers} keys={keys} />
        )}
      </CardContent>
    </Card>
  );
}
