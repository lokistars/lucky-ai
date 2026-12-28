import { CircleAlert, KeyRound, Pencil, Plus, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";

import { CopyButton } from "@/components/copy-button";
import { ModelSelect } from "@/components/model-select";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { Dialog } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Tooltip } from "@/components/ui/tooltip";
import { api } from "@/lib/api";
import type { AliasRec, APIKeyRec, ProviderRec } from "@/lib/types";

interface KeyForm {
  name: string;
  models: string[];
  enabled: boolean;
}

const EMPTY: KeyForm = { name: "", models: [], enabled: true };

function maskKey(key: string): string {
  if (key.length <= 12) return key;
  return `${key.slice(0, 8)}…${key.slice(-4)}`;
}

export function KeysPanel({
  gatewayKey,
  keys,
  providers,
  aliases,
  onChanged,
}: {
  gatewayKey: string;
  keys: APIKeyRec[];
  providers: ProviderRec[];
  aliases: AliasRec[];
  onChanged: () => void;
}) {
  const [formOpen, setFormOpen] = useState(false);
  const [editingId, setEditingId] = useState<number | null>(null);
  const [form, setForm] = useState<KeyForm>(EMPTY);
  const [busy, setBusy] = useState(false);
  const [formError, setFormError] = useState("");
  const [listError, setListError] = useState("");
  const [deleting, setDeleting] = useState<APIKeyRec | null>(null);

  const modelOptions = useMemo(() => {
    const set = new Set<string>();
    for (const p of providers) {
      if (!p.enabled) continue;
      for (const m of p.models) set.add(m);
    }
    for (const a of aliases) {
      if (a.enabled && a.resolved) set.add(a.alias);
    }
    return [...set].sort();
  }, [providers, aliases]);
  const modelSet = useMemo(() => new Set(modelOptions), [modelOptions]);

  const startCreate = () => {
    setEditingId(null);
    setForm(EMPTY);
    setFormError("");
    setFormOpen(true);
  };

  const startEdit = (k: APIKeyRec) => {
    setEditingId(k.id);
    setForm({ name: k.name, models: k.models, enabled: k.enabled });
    setFormError("");
    setFormOpen(true);
  };

  const submit = async () => {
    setBusy(true);
    setFormError("");
    const body = JSON.stringify({
      name: form.name.trim(),
      models: form.models,
      enabled: form.enabled,
    });
    try {
      if (editingId === null) {
        await api("/admin/keys", gatewayKey, { method: "POST", body });
      } else {
        await api(`/admin/keys/${editingId}`, gatewayKey, { method: "PUT", body });
      }
      setFormOpen(false);
      onChanged();
    } catch (e) {
      setFormError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const toggleEnabled = async (k: APIKeyRec) => {
    try {
      await api(`/admin/keys/${k.id}`, gatewayKey, {
        method: "PUT",
        body: JSON.stringify({ name: k.name, models: k.models, enabled: !k.enabled }),
      });
      onChanged();
    } catch (e) {
      setListError(e instanceof Error ? e.message : String(e));
    }
  };

  const doDelete = async () => {
    if (!deleting) return;
    try {
      await api(`/admin/keys/${deleting.id}`, gatewayKey, { method: "DELETE" });
      setDeleting(null);
      onChanged();
    } catch (e) {
      setListError(e instanceof Error ? e.message : String(e));
      setDeleting(null);
    }
  };

  return (
    <Card className="gap-0 py-0">
      <CardHeader className="border-b py-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <CardTitle>Keys</CardTitle>
            <CardDescription>
              下游调用网关使用的 API Key；每个 Key 可单独配置可用模型（不选表示允许全部模型）。
            </CardDescription>
          </div>
          <Button onClick={startCreate}>
            <Plus className="size-4" />
            创建 Key
          </Button>
        </div>
      </CardHeader>
      <CardContent className="px-0">
        {listError && (
          <div className="m-6 flex items-center gap-2 rounded-md border border-destructive/30 bg-destructive/8 px-3 py-2 text-xs text-destructive">
            <CircleAlert className="size-3.5 shrink-0" />
            {listError}
          </div>
        )}
        <table className="w-full text-sm">
          <thead>
            <tr className="border-b text-left text-xs text-muted-foreground">
              <th className="px-6 py-2.5 font-medium">名称</th>
              <th className="px-3 py-2.5 font-medium">Key</th>
              <th className="px-3 py-2.5 font-medium">可用模型</th>
              <th className="px-3 py-2.5 font-medium">启用</th>
              <th className="px-6 py-2.5 text-right font-medium">操作</th>
            </tr>
          </thead>
          <tbody>
            {keys.map((k) => {
              const stale = k.models.filter((m) => !modelSet.has(m));
              return (
                <tr key={k.id} className="border-b transition-colors last:border-b-0 hover:bg-muted/40">
                  <td className="px-6 py-3">
                    <span className="font-medium">{k.name || `#${k.id}`}</span>
                  </td>
                  <td className="px-3 py-3">
                    <span className="flex items-center gap-1.5">
                      <Tooltip content={k.key}>
                        <span className="font-mono text-xs">{maskKey(k.key)}</span>
                      </Tooltip>
                      <CopyButton text={k.key} title="复制 API Key" className="size-5" />
                    </span>
                  </td>
                  <td className="px-3 py-3">
                    {k.models.length === 0 ? (
                      <Badge variant="secondary">全部模型</Badge>
                    ) : (
                      <div className="flex max-w-80 flex-wrap items-center gap-1">
                        {k.models.slice(0, 4).map((m) => (
                          <Tooltip
                            key={m}
                            content={modelSet.has(m) ? m : "该模型当前不可用（供应商/别名已禁用或删除）"}
                          >
                            <span>
                              <Badge
                                variant={modelSet.has(m) ? "outline" : "destructive"}
                                className="font-mono text-[11px]"
                              >
                                {m}
                              </Badge>
                            </span>
                          </Tooltip>
                        ))}
                        {k.models.length > 4 && (
                          <Badge variant="outline" className="font-mono text-[11px]">
                            +{k.models.length - 4}
                          </Badge>
                        )}
                        {stale.length > 0 && (
                          <Tooltip content={stale.join(", ")}>
                            <span className="text-[11px] text-destructive">{stale.length} 个已失效</span>
                          </Tooltip>
                        )}
                      </div>
                    )}
                  </td>
                  <td className="px-3 py-3">
                    <Switch
                      checked={k.enabled}
                      onCheckedChange={() => void toggleEnabled(k)}
                      aria-label={`切换 ${k.name || k.id} 启用状态`}
                    />
                  </td>
                  <td className="px-6 py-3">
                    <div className="flex items-center justify-end gap-1">
                      <Button variant="ghost" size="icon-sm" aria-label="编辑" onClick={() => startEdit(k)}>
                        <Pencil className="size-3.5" />
                      </Button>
                      <Button
                        variant="destructive-ghost"
                        size="icon-sm"
                        aria-label="删除"
                        onClick={() => setDeleting(k)}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    </div>
                  </td>
                </tr>
              );
            })}
            {keys.length === 0 && (
              <tr>
                <td colSpan={5} className="px-6 py-10 text-center text-sm text-muted-foreground">
                  还没有 API Key。点击右上角「创建 Key」创建第一个；首次启动默认会自动生成一个名为 default 的 Key。
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </CardContent>

      <Dialog
        open={formOpen}
        onOpenChange={(v) => {
          setFormOpen(v);
          if (!v) setFormError("");
        }}
        title={editingId === null ? "创建 API Key" : `编辑 API Key #${editingId}`}
        description="保存后立即生效；Key 值由服务端自动生成。"
        className="max-w-lg"
        footer={
          <>
            <Button variant="ghost" onClick={() => setFormOpen(false)} disabled={busy}>
              取消
            </Button>
            <Button onClick={() => void submit()} disabled={busy}>
              {busy ? "保存中…" : "保存"}
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-4">
          {formError && (
            <div className="flex items-center gap-2 rounded-md border border-destructive/30 bg-destructive/8 px-3 py-2 text-xs text-destructive">
              <CircleAlert className="size-3.5 shrink-0" />
              <span className="break-all">{formError}</span>
            </div>
          )}
          <label className="flex flex-col gap-1.5 text-xs font-medium">
            名称
            <Input
              value={form.name}
              onChange={(e) => setForm({ ...form, name: e.target.value })}
              placeholder="如 文档助手 / 测试环境"
            />
          </label>
          <label className="flex flex-col gap-1.5 text-xs font-medium">
            可用模型（不选表示允许全部模型）
            <ModelSelect
              value={form.models}
              onChange={(models) => setForm({ ...form, models })}
              options={modelOptions}
            />
            {form.models.length > 0 && (
              <span className="text-[11px] font-normal text-muted-foreground">
                该 Key 只能调用已勾选的模型；未勾选的模型在 /v1/models 中不可见，调用会返回 403。
              </span>
            )}
          </label>
          <label className="flex items-center justify-between gap-4 rounded-md border px-3 py-2.5">
            <span className="flex items-center gap-2 text-xs font-medium">
              <KeyRound className="size-3.5 text-muted-foreground" />
              启用
            </span>
            <Switch
              checked={form.enabled}
              onCheckedChange={(v) => setForm({ ...form, enabled: v })}
              aria-label="启用 Key"
            />
          </label>
        </div>
      </Dialog>

      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(v) => {
          if (!v) setDeleting(null);
        }}
        title="删除 API Key"
        description={
          deleting ? `确认删除「${deleting.name || `#${deleting.id}`}」？删除后使用该 Key 的请求会立即返回 401。` : ""
        }
        confirmLabel="删除"
        destructive
        onConfirm={() => void doDelete()}
      />
    </Card>
  );
}
