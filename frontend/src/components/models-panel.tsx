import { Check, CircleAlert, Pencil, Plus, Trash2, X } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { CopyButton } from "@/components/copy-button";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { Dialog } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Tooltip } from "@/components/ui/tooltip";
import { api } from "@/lib/api";
import type { AliasRec, ModelPriceRec, ProviderRec } from "@/lib/types";
import { fmtPricePerMillion } from "@/lib/utils";

interface AliasForm {
  alias: string;
  provider: string;
  model: string;
  enabled: boolean;
}

const EMPTY: AliasForm = { alias: "", provider: "", model: "", enabled: true };

interface PriceForm {
  input_price: string;
  output_price: string;
  cache_read_price: string;
  cache_write_price: string;
}

const EMPTY_PRICE_FORM: PriceForm = {
  input_price: "",
  output_price: "",
  cache_read_price: "",
  cache_write_price: "",
};

const priceKey = (provider: string, model: string) => `${provider}\x1f${model}`;

const formFromPrice = (p?: ModelPriceRec): PriceForm =>
  p
    ? {
        input_price: p.input_price,
        output_price: p.output_price,
        cache_read_price: p.cache_read_price,
        cache_write_price: p.cache_write_price,
      }
    : EMPTY_PRICE_FORM;

type PriceGroup = "io" | "cache";

function PriceValue({ value }: { value: string }) {
  const empty = !value.trim();
  return (
    <Tooltip content={empty ? "未填写，按免费计算" : ""}>
      <span>{empty ? <span className="text-muted-foreground">—</span> : fmtPricePerMillion(value)}</span>
    </Tooltip>
  );
}

function PricePair({
  first,
  second,
  firstLabel,
  secondLabel,
}: {
  first: string;
  second: string;
  firstLabel: string;
  secondLabel: string;
}) {
  const f = first.trim() ? fmtPricePerMillion(first) : "—";
  const s = second.trim() ? fmtPricePerMillion(second) : "—";
  return (
    <Tooltip content={`${firstLabel} ${f} / ${secondLabel} ${s}（每 1M token）`}>
      <span className="font-mono text-xs tabular-nums decoration-muted-foreground/40 underline decoration-dotted underline-offset-4">
        <PriceValue value={first} />
        <span className="mx-1 text-muted-foreground">/</span>
        <PriceValue value={second} />
      </span>
    </Tooltip>
  );
}

function PriceInputRow({
  label,
  value,
  onChange,
  onSave,
  onCancel,
  autoFocus,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  onSave: () => void;
  onCancel: () => void;
  autoFocus?: boolean;
}) {
  return (
    <div className="flex items-center gap-1.5">
      <span className="shrink-0 text-[11px] text-muted-foreground">{label}</span>
      <Input
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter") onSave();
          if (e.key === "Escape") onCancel();
        }}
        autoFocus={autoFocus}
        placeholder="0.000002"
        inputMode="decimal"
        aria-label={`${label}价格（每 token 美元）`}
        className="h-7 w-20 px-2 font-mono text-xs"
      />
    </div>
  );
}

function PriceEditActions({ busy, onSave, onCancel }: { busy: boolean; onSave: () => void; onCancel: () => void }) {
  return (
    <div className="flex items-center gap-1">
      <Tooltip content="保存">
        <span className="inline-flex">
          <Button variant="ghost" size="icon-sm" aria-label="保存价格" disabled={busy} onClick={onSave}>
            <Check className="size-3.5" />
          </Button>
        </span>
      </Tooltip>
      <Tooltip content="取消">
        <span className="inline-flex">
          <Button variant="ghost" size="icon-sm" aria-label="取消编辑" disabled={busy} onClick={onCancel}>
            <X className="size-3.5" />
          </Button>
        </span>
      </Tooltip>
      {busy && <span className="text-[11px] text-muted-foreground">保存中…</span>}
    </div>
  );
}

type SubTab = "real" | "alias";

export function ModelsPanel({
  gatewayKey,
  providers,
  aliases,
  onAliasesChanged,
}: {
  gatewayKey: string;
  providers: ProviderRec[];
  aliases: AliasRec[];
  onAliasesChanged: () => void;
}) {
  const [sub, setSub] = useState<SubTab>("real");
  const [formOpen, setFormOpen] = useState(false);
  const [editingId, setEditingId] = useState<number | null>(null);
  const [form, setForm] = useState<AliasForm>(EMPTY);
  const [busy, setBusy] = useState(false);
  const [formError, setFormError] = useState("");
  const [deleting, setDeleting] = useState<AliasRec | null>(null);
  const [listError, setListError] = useState("");
  const [prices, setPrices] = useState<ModelPriceRec[]>([]);
  const [editingPrice, setEditingPrice] = useState<{ key: string; group: PriceGroup } | null>(null);
  const [editForm, setEditForm] = useState<PriceForm>(EMPTY_PRICE_FORM);
  const [priceBusy, setPriceBusy] = useState(false);
  const [priceErrors, setPriceErrors] = useState<Record<string, string>>({});

  const realRows = providers.flatMap((p) =>
    p.models.map((m) => ({ key: `p:${p.name}:${m}`, name: m, provider: p.name })),
  );
  const realCount = realRows.length;
  const aliasCount = aliases.length;

  const loadPrices = useCallback(async () => {
    try {
      setPrices(await api<ModelPriceRec[]>("/admin/model-prices", gatewayKey));
    } catch (e) {
      setListError(e instanceof Error ? e.message : String(e));
    }
  }, [gatewayKey]);

  useEffect(() => {
    void loadPrices();
  }, [loadPrices]);

  const priceFor = (provider: string, model: string) =>
    prices.find((p) => p.provider === provider && p.model === model);

  const startPriceEdit = (provider: string, model: string, group: PriceGroup) => {
    setEditForm(formFromPrice(priceFor(provider, model)));
    setPriceErrors((prev) => ({ ...prev, [priceKey(provider, model)]: "" }));
    setEditingPrice({ key: priceKey(provider, model), group });
  };

  const cancelPriceEdit = () => {
    if (priceBusy) return;
    setEditingPrice(null);
    setEditForm(EMPTY_PRICE_FORM);
  };

  const savePriceEdit = async (provider: string, model: string) => {
    if (!editingPrice || priceBusy) return;
    const key = priceKey(provider, model);
    setPriceBusy(true);
    setPriceErrors((prev) => ({ ...prev, [key]: "" }));
    try {
      const saved = await api<ModelPriceRec>("/admin/model-prices", gatewayKey, {
        method: "PUT",
        body: JSON.stringify({ provider, model, ...editForm }),
      });
      setPrices((list) => {
        const rest = list.filter((p) => !(p.provider === provider && p.model === model));
        const priced = [saved.input_price, saved.output_price, saved.cache_read_price, saved.cache_write_price].some(
          (v) => v.trim() !== "",
        );
        return priced ? [...rest, saved] : rest;
      });
      setEditingPrice(null);
      setEditForm(EMPTY_PRICE_FORM);
    } catch (e) {
      setPriceErrors((prev) => ({
        ...prev,
        [key]: e instanceof Error ? e.message : String(e),
      }));
    } finally {
      setPriceBusy(false);
    }
  };

  const startCreate = () => {
    setEditingId(null);
    setForm(EMPTY);
    setFormError("");
    setFormOpen(true);
  };

  const startEdit = (a: AliasRec) => {
    setEditingId(a.id);
    setForm({ alias: a.alias, provider: a.provider, model: a.model, enabled: a.enabled });
    setFormError("");
    setFormOpen(true);
  };

  const submit = async () => {
    setBusy(true);
    setFormError("");
    try {
      if (editingId === null) {
        await api(`/admin/aliases`, gatewayKey, { method: "POST", body: JSON.stringify(form) });
      } else {
        await api(`/admin/aliases/${editingId}`, gatewayKey, { method: "PUT", body: JSON.stringify(form) });
      }
      setFormOpen(false);
      onAliasesChanged();
    } catch (e) {
      setFormError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const toggleEnabled = async (a: AliasRec) => {
    try {
      await api(`/admin/aliases/${a.id}`, gatewayKey, {
        method: "PUT",
        body: JSON.stringify({ alias: a.alias, provider: a.provider, model: a.model, enabled: !a.enabled }),
      });
      onAliasesChanged();
    } catch (e) {
      setListError(e instanceof Error ? e.message : String(e));
    }
  };

  const doDelete = async () => {
    if (!deleting) return;
    try {
      await api(`/admin/aliases/${deleting.id}`, gatewayKey, { method: "DELETE" });
      setDeleting(null);
      onAliasesChanged();
    } catch (e) {
      setListError(e instanceof Error ? e.message : String(e));
      setDeleting(null);
    }
  };

  const target = form.provider && form.model ? `${form.provider}\x1f${form.model}` : "";

  return (
    <Card className="gap-0 py-0">
      <CardHeader className="border-b py-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <CardTitle>模型</CardTitle>
            <CardDescription>
              网关对外暴露的模型全集（GET
              /v1/models）。真实模型来自供应商声明，别名是额外的映射；与真实模型同名时真实模型优先。价格按「输入 /
              输出」「缓存读取 / 写入」两组单行展示（$/1M），点右侧铅笔填写每 token 美元单价（如
              0.000002）；留空项按免费计。
            </CardDescription>
          </div>
          {sub === "alias" && (
            <Button onClick={startCreate}>
              <Plus className="size-4" />
              添加别名
            </Button>
          )}
        </div>
        <div className="flex gap-1 border-b">
          <button
            type="button"
            onClick={() => setSub("real")}
            className={`-mb-px border-b-2 px-3 pb-2 text-sm font-medium transition-colors ${
              sub === "real"
                ? "border-foreground text-foreground"
                : "border-transparent text-muted-foreground hover:text-foreground"
            }`}
          >
            可用模型（{realCount}）
          </button>
          <button
            type="button"
            onClick={() => setSub("alias")}
            className={`-mb-px border-b-2 px-3 pb-2 text-sm font-medium transition-colors ${
              sub === "alias"
                ? "border-foreground text-foreground"
                : "border-transparent text-muted-foreground hover:text-foreground"
            }`}
          >
            别名（{aliasCount}）
          </button>
        </div>
      </CardHeader>
      <CardContent className="px-0">
        {listError && (
          <div className="m-6 flex items-center gap-2 rounded-md border border-destructive/30 bg-destructive/8 px-3 py-2 text-xs text-destructive">
            <CircleAlert className="size-3.5 shrink-0" />
            {listError}
          </div>
        )}

        {sub === "real" && (
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <colgroup>
                <col className="w-[260px]" />
                <col className="w-[110px]" />
                <col />
                <col />
              </colgroup>
              <thead>
                <tr className="border-b text-left text-xs text-muted-foreground">
                  <th className="px-6 py-2.5 font-medium">名称</th>
                  <th className="px-3 py-2.5 font-medium">供应商</th>
                  <th className="px-3 py-2.5 font-medium whitespace-nowrap">输入 / 输出 $/1M</th>
                  <th className="px-3 py-2.5 font-medium whitespace-nowrap">缓存读取 / 写入 $/1M</th>
                </tr>
              </thead>
              <tbody>
                {realRows.map((r) => {
                  const key = priceKey(r.provider, r.name);
                  const form = formFromPrice(priceFor(r.provider, r.name));
                  const error = priceErrors[key];
                  const editing = editingPrice?.key === key ? editingPrice.group : null;
                  const save = () => void savePriceEdit(r.provider, r.name);
                  const start = (group: PriceGroup) => startPriceEdit(r.provider, r.name, group);
                  const field = (name: keyof PriceForm) => (v: string) => setEditForm((f) => ({ ...f, [name]: v }));
                  return (
                    <tr key={r.key} className="group border-b transition-colors last:border-b-0 hover:bg-muted/40">
                      <td className="px-6 py-3 align-top">
                        <span className="flex min-w-0 items-center gap-1.5">
                          <Tooltip content={r.name}>
                            <span className="truncate font-mono">{r.name}</span>
                          </Tooltip>
                          <CopyButton
                            text={r.name}
                            title={`复制 ${r.name}`}
                            className="shrink-0 opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100"
                          />
                        </span>
                        {error && <div className="mt-1 max-w-56 text-[11px] break-all text-destructive">{error}</div>}
                      </td>
                      <td className="px-3 py-3 align-top whitespace-nowrap">
                        <Badge variant="secondary">{r.provider}</Badge>
                      </td>
                      <td className="px-3 py-3 align-middle whitespace-nowrap">
                        {editing === "io" ? (
                          <div className="flex items-center gap-2">
                            <div className="flex items-center gap-2">
                              <PriceInputRow
                                label="输入"
                                value={editForm.input_price}
                                onChange={field("input_price")}
                                onSave={save}
                                onCancel={cancelPriceEdit}
                                autoFocus
                              />
                              <PriceInputRow
                                label="输出"
                                value={editForm.output_price}
                                onChange={field("output_price")}
                                onSave={save}
                                onCancel={cancelPriceEdit}
                              />
                            </div>
                            <PricePair
                              first={editForm.input_price}
                              second={editForm.output_price}
                              firstLabel="输入"
                              secondLabel="输出"
                            />
                            <PriceEditActions busy={priceBusy} onSave={save} onCancel={cancelPriceEdit} />
                          </div>
                        ) : (
                          <div className="flex items-center gap-2">
                            <PricePair
                              first={form.input_price}
                              second={form.output_price}
                              firstLabel="输入"
                              secondLabel="输出"
                            />
                            <Tooltip content="编辑输入 / 输出价格">
                              <span className="inline-flex">
                                <Button
                                  variant="ghost"
                                  size="icon-sm"
                                  aria-label={`编辑 ${r.name} 输入输出价格`}
                                  disabled={priceBusy || editingPrice !== null}
                                  onClick={() => start("io")}
                                >
                                  <Pencil className="size-3.5" />
                                </Button>
                              </span>
                            </Tooltip>
                          </div>
                        )}
                      </td>
                      <td className="px-3 py-3 align-middle whitespace-nowrap">
                        {editing === "cache" ? (
                          <div className="flex items-center gap-2">
                            <div className="flex items-center gap-2">
                              <PriceInputRow
                                label="读取"
                                value={editForm.cache_read_price}
                                onChange={field("cache_read_price")}
                                onSave={save}
                                onCancel={cancelPriceEdit}
                                autoFocus
                              />
                              <PriceInputRow
                                label="写入"
                                value={editForm.cache_write_price}
                                onChange={field("cache_write_price")}
                                onSave={save}
                                onCancel={cancelPriceEdit}
                              />
                            </div>
                            <PricePair
                              first={editForm.cache_read_price}
                              second={editForm.cache_write_price}
                              firstLabel="缓存读取"
                              secondLabel="缓存写入"
                            />
                            <PriceEditActions busy={priceBusy} onSave={save} onCancel={cancelPriceEdit} />
                          </div>
                        ) : (
                          <div className="flex items-center gap-2">
                            <PricePair
                              first={form.cache_read_price}
                              second={form.cache_write_price}
                              firstLabel="缓存读取"
                              secondLabel="缓存写入"
                            />
                            <Tooltip content="编辑缓存读取 / 写入价格">
                              <span className="inline-flex">
                                <Button
                                  variant="ghost"
                                  size="icon-sm"
                                  aria-label={`编辑 ${r.name} 缓存价格`}
                                  disabled={priceBusy || editingPrice !== null}
                                  onClick={() => start("cache")}
                                >
                                  <Pencil className="size-3.5" />
                                </Button>
                              </span>
                            </Tooltip>
                          </div>
                        )}
                      </td>
                    </tr>
                  );
                })}
                {realRows.length === 0 && (
                  <tr>
                    <td colSpan={4} className="px-6 py-10 text-center text-sm text-muted-foreground">
                      还没有可用模型。先在「供应商」里添加并启用供应商，网关会自动拉取其声明的模型。
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        )}

        {sub === "alias" && (
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b text-left text-xs text-muted-foreground">
                <th className="px-6 py-2.5 font-medium">名称</th>
                <th className="px-3 py-2.5 font-medium">路由目标</th>
                <th className="px-3 py-2.5 font-medium">状态</th>
                <th className="px-3 py-2.5 font-medium">启用</th>
                <th className="px-6 py-2.5 text-right font-medium">操作</th>
              </tr>
            </thead>
            <tbody>
              {aliases.map((a) => (
                <tr key={a.id} className="group border-b transition-colors last:border-b-0 hover:bg-muted/40">
                  <td className="px-6 py-3">
                    <span className="flex items-center gap-1.5">
                      <span className="font-mono">{a.alias}</span>
                      <CopyButton
                        text={a.alias}
                        title={`复制 ${a.alias}`}
                        className="opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100"
                      />
                    </span>
                  </td>
                  <td className="px-3 py-3">
                    <span className="font-mono text-xs text-muted-foreground">
                      {a.provider} / {a.model}
                    </span>
                  </td>
                  <td className="px-3 py-3">
                    {!a.resolved ? (
                      <Tooltip content="目标供应商或模型已不存在，使用该别名会返回 model_not_found">
                        <span className="text-xs text-destructive">目标失效</span>
                      </Tooltip>
                    ) : (
                      <span className="text-xs text-muted-foreground">—</span>
                    )}
                  </td>
                  <td className="px-3 py-3">
                    <Switch
                      checked={a.enabled}
                      onCheckedChange={() => void toggleEnabled(a)}
                      aria-label={`切换 ${a.alias} 启用状态`}
                    />
                  </td>
                  <td className="px-6 py-3">
                    <div className="flex items-center justify-end gap-1">
                      <Button variant="ghost" size="icon-sm" aria-label="编辑" onClick={() => startEdit(a)}>
                        <Pencil className="size-3.5" />
                      </Button>
                      <Button
                        variant="destructive-ghost"
                        size="icon-sm"
                        aria-label="删除"
                        onClick={() => setDeleting(a)}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    </div>
                  </td>
                </tr>
              ))}
              {aliases.length === 0 && (
                <tr>
                  <td colSpan={5} className="px-6 py-10 text-center text-sm text-muted-foreground">
                    还没有别名。点右上角「添加别名」创建映射，例如把 company-gpt 指向某个供应商的真实模型。
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        )}
      </CardContent>

      <Dialog
        open={formOpen}
        onOpenChange={(v) => {
          setFormOpen(v);
          if (!v) setFormError("");
        }}
        title={editingId === null ? "添加模型别名" : `编辑别名 #${editingId}`}
        description="别名全局唯一；保存后立即生效。"
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setFormOpen(false)} disabled={busy}>
              取消
            </Button>
            <Button
              onClick={() => void submit()}
              disabled={busy || !form.alias.trim() || !form.provider || !form.model}
            >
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
            别名（客户端使用的名字）
            <Input
              value={form.alias}
              onChange={(e) => setForm({ ...form, alias: e.target.value })}
              placeholder="如 company-gpt"
              className="font-mono"
            />
          </label>
          <label className="flex flex-col gap-1.5 text-xs font-medium">
            目标模型（供应商 + 真实模型）
            <Select
              value={target}
              onValueChange={(v) => {
                const [p, m] = v.split("\x1f");
                setForm({ ...form, provider: p ?? "", model: m ?? "" });
              }}
              options={providers.flatMap((p) =>
                p.models.map((m) => ({ value: `${p.name}\x1f${m}`, label: `${m}（${p.name}）` })),
              )}
              searchable
              aria-label="目标模型"
            />
          </label>
          <label className="flex items-center justify-between gap-4 rounded-md border px-3 py-2.5">
            <span className="text-xs font-medium">启用</span>
            <Switch
              checked={form.enabled}
              onCheckedChange={(v) => setForm({ ...form, enabled: v })}
              aria-label="启用别名"
            />
          </label>
        </div>
      </Dialog>

      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(v) => {
          if (!v) setDeleting(null);
        }}
        title="删除别名"
        description={
          deleting ? `确认删除别名「${deleting.alias}」？删除后使用该名称的请求将返回 model_not_found。` : ""
        }
        confirmLabel="删除"
        destructive
        onConfirm={() => void doDelete()}
      />
    </Card>
  );
}

export function useAliases(gatewayKey: string) {
  const [aliases, setAliases] = useState<AliasRec[]>([]);
  const load = useCallback(async () => {
    try {
      setAliases(await api<AliasRec[]>("/admin/aliases", gatewayKey));
    } catch {}
  }, [gatewayKey]);
  useEffect(() => {
    void load();
  }, [load]);
  return { aliases, reload: load };
}
