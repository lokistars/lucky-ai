import { CircleAlert, Settings } from "lucide-react";
import { useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Tooltip } from "@/components/ui/tooltip";
import { api } from "@/lib/api";
import type { GatewaySettings } from "@/lib/types";

const MIN_DAYS = 1;
const MAX_DAYS = 3650;

export function SettingsButton({ gatewayKey }: { gatewayKey: string }) {
  const [open, setOpen] = useState(false);
  const [days, setDays] = useState("90");
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!open) return;
    let cancelled = false;
    setLoading(true);
    setError("");
    api<GatewaySettings>("/admin/settings", gatewayKey)
      .then((s) => {
        if (!cancelled) setDays(String(s.usage_retention_days));
      })
      .catch((e) => {
        if (!cancelled) setError(e instanceof Error ? e.message : String(e));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [open, gatewayKey]);

  const save = async () => {
    const n = Number(days);
    if (!Number.isInteger(n) || n < MIN_DAYS || n > MAX_DAYS) {
      setError(`保留天数需为 ${MIN_DAYS}–${MAX_DAYS} 之间的整数`);
      return;
    }
    setSaving(true);
    setError("");
    try {
      await api<{ usage_retention_days: number; pruned: number }>("/admin/settings", gatewayKey, {
        method: "PUT",
        body: JSON.stringify({ usage_retention_days: n }),
      });
      setOpen(false);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      <Tooltip content="设置">
        <Button variant="ghost" size="icon-sm" aria-label="设置" onClick={() => setOpen(true)}>
          <Settings />
        </Button>
      </Tooltip>
      <Dialog
        open={open}
        onOpenChange={(next) => {
          if (!saving) setOpen(next);
        }}
        title="设置"
        description="网关运行参数，保存后立即生效并持久化到 SQLite。"
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setOpen(false)} disabled={saving}>
              取消
            </Button>
            <Button onClick={() => void save()} disabled={loading || saving || !days.trim()}>
              {saving ? "保存中…" : "保存"}
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-4">
          {error && (
            <div className="flex items-start gap-1.5 rounded-md border border-destructive/30 bg-destructive/8 px-3 py-2 text-xs text-destructive">
              <CircleAlert className="mt-0.5 size-3.5 shrink-0" />
              <span className="break-all">{error}</span>
            </div>
          )}
          <label className="flex flex-col gap-1.5 text-xs font-medium">
            用量数据保留天数
            <div className="flex items-center gap-2">
              <Input
                type="number"
                min={MIN_DAYS}
                max={MAX_DAYS}
                step={1}
                value={days}
                onChange={(e) => setDays(e.target.value)}
                disabled={loading || saving}
                className="w-32"
              />
              <span className="text-xs font-normal text-muted-foreground">天</span>
            </div>
            <span className="text-[11px] leading-relaxed font-normal text-muted-foreground">
              超过该天数的用量明细（usage_events）会被自动清理；启动时与之后每 24
              小时执行一次，保存后立即按新窗口清理一次。 此处保存的值优先于配置文件中的 [usage] retention_days（默认 90
              天）。
            </span>
          </label>
        </div>
      </Dialog>
    </>
  );
}
