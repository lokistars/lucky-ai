import {
  BarChart3,
  Boxes,
  CircleAlert,
  CircleCheck,
  Cpu,
  Home,
  KeyRound,
  ListChecks,
  LogOut,
  type LucideIcon,
  Pencil,
  Plus,
  RadioTower,
  RefreshCw,
  Trash2,
} from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { CopyButton } from "@/components/copy-button";
import { ThemeToggle } from "@/components/core/theme-toggle";
import { KeysPanel } from "@/components/keys-panel";
import { KoiLogo } from "@/components/koi-logo";
import { LoginScreen } from "@/components/login-screen";
import { ModelSelect } from "@/components/model-select";
import { ModelsPanel, useAliases } from "@/components/models-panel";
import { SettingsButton } from "@/components/settings-button";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { Dialog } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Tooltip } from "@/components/ui/tooltip";
import { UsagePanel } from "@/components/usage-panel";
import { api } from "@/lib/api";
import { ADMIN_UNAUTHORIZED_EVENT, clearAdminToken, getAdminToken, setAdminToken } from "@/lib/auth";
import type { APIKeyRec, ProviderRec } from "@/lib/types";
import { cn } from "@/lib/utils";

type Tab = "overview" | "providers" | "models" | "keys" | "usage";

interface ProviderInput {
  name: string;
  type: string;
  enabled: boolean;
  base_url: string;
  api_key: string;
  auth_header: string;
  models: string[];
  default_model: string;
}

const EMPTY_FORM: ProviderInput = {
  name: "",
  type: "openai-compat",
  enabled: true,
  base_url: "",
  api_key: "",
  auth_header: "",
  models: [],
  default_model: "",
};

export default function App() {
  const [token, setToken] = useState<string | null>(() => getAdminToken());
  const [checking, setChecking] = useState<boolean>(() => Boolean(getAdminToken()));

  useEffect(() => {
    const initial = getAdminToken();
    if (!initial) {
      setChecking(false);
      return;
    }
    let cancelled = false;
    api<{ username: string }>("/admin/auth/me", initial)
      .then(() => {
        if (!cancelled) setToken(initial);
      })
      .catch(() => {
        if (!cancelled) {
          clearAdminToken();
          setToken(null);
        }
      })
      .finally(() => {
        if (!cancelled) setChecking(false);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    const onUnauthorized = () => setToken(null);
    window.addEventListener(ADMIN_UNAUTHORIZED_EVENT, onUnauthorized);
    return () => window.removeEventListener(ADMIN_UNAUTHORIZED_EVENT, onUnauthorized);
  }, []);

  const handleLogin = (nextToken: string) => {
    setAdminToken(nextToken);
    setToken(nextToken);
    setChecking(false);
  };

  const handleLogout = () => {
    if (token) {
      void api<void>("/admin/auth/logout", token, { method: "POST" }).catch(() => {});
    }
    clearAdminToken();
    setToken(null);
  };

  if (checking) {
    return (
      <div className="flex h-full items-center justify-center bg-muted/40 text-sm text-muted-foreground">
        正在验证登录状态…
      </div>
    );
  }
  if (!token) {
    return <LoginScreen onLogin={handleLogin} />;
  }
  return <AdminApp key={token} token={token} onLogout={handleLogout} />;
}

function AdminApp({ token, onLogout }: { token: string; onLogout: () => void }) {
  const key = token;
  const [tab, setTab] = useState<Tab>("overview");
  const { aliases, reload: loadAliases } = useAliases(key);

  const [keys, setKeys] = useState<APIKeyRec[]>([]);
  const [providers, setProviders] = useState<ProviderRec[]>([]);
  const [expandedModels, setExpandedModels] = useState<Set<number>>(new Set());
  const [pingResults, setPingResults] = useState<
    Record<number, { state: "pending" } | { state: "ok"; ms: number } | { state: "err"; msg: string }>
  >({});
  const [types, setTypes] = useState<string[]>([]);
  const [form, setForm] = useState<ProviderInput>(EMPTY_FORM);
  const [editingId, setEditingId] = useState<number | null>(null);
  const [formModels, setFormModels] = useState<string[]>([]);
  const [fetchedOptions, setFetchedOptions] = useState<string[]>([]);
  const [formOpen, setFormOpen] = useState(false);
  const [fetchingModels, setFetchingModels] = useState(false);
  const [modelFetchError, setModelFetchError] = useState("");
  const [editingHasKey, setEditingHasKey] = useState(false);
  const [keyFocused, setKeyFocused] = useState(false);
  const [deleting, setDeleting] = useState<ProviderRec | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [pingOpen, setPingOpen] = useState(false);
  const [pingModel, setPingModel] = useState("");
  const [pingState, setPingState] = useState<
    | { state: "idle" }
    | { state: "pending" }
    | { state: "ok"; ms: number; detail: string }
    | { state: "err"; detail: string }
  >({ state: "idle" });
  const [concurrency, setConcurrency] = useState<Record<string, number>>({});
  const [gateway, setGateway] = useState<{ allow_anonymous: boolean; base_url: string } | null>(null);

  useEffect(() => {
    if (form.default_model && !formModels.includes(form.default_model)) {
      setForm((f) => ({ ...f, default_model: "" }));
    }
  }, [formModels, form.default_model]);

  const loadGateway = useCallback(async () => {
    try {
      setGateway(await api<{ allow_anonymous: boolean; base_url: string }>("/admin/gateway", key));
    } catch {}
  }, [key]);

  useEffect(() => {
    void loadGateway();
  }, [loadGateway]);

  const loadKeys = useCallback(async () => {
    try {
      setKeys(await api<APIKeyRec[]>("/admin/keys", key));
    } catch {}
  }, [key]);

  useEffect(() => {
    void loadKeys();
  }, [loadKeys]);

  useEffect(() => {
    const es = new EventSource("/admin/usage/concurrency/stream");
    es.addEventListener("snapshot", (e) => {
      try {
        const data = JSON.parse((e as MessageEvent).data) as {
          providers: { name: string; in_flight: number }[];
        };
        const map: Record<string, number> = {};
        for (const p of data.providers) map[p.name] = p.in_flight;
        setConcurrency(map);
      } catch {}
    });
    return () => es.close();
  }, []);

  const loadProviders = useCallback(async () => {
    try {
      const [p, t] = await Promise.all([
        api<{ providers: ProviderRec[] }>("/admin/providers", key),
        api<{ types: string[] }>("/admin/provider-types", key),
      ]);
      setProviders(p.providers ?? []);
      setTypes(t.types ?? []);
      setError("");
    } catch (e) {
      setError(String(e));
    }
  }, [key]);

  useEffect(() => {
    void loadProviders();
  }, [loadProviders]);

  const toggleModels = (id: number) => {
    setExpandedModels((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const probeProvider = async (p: ProviderRec) => {
    setPingResults((r) => ({ ...r, [p.id]: { state: "pending" } }));
    try {
      const data = await api<{ latency_ms: number }>(`/llm_ping?provider=${encodeURIComponent(p.name)}`, key);
      setPingResults((r) => ({ ...r, [p.id]: { state: "ok", ms: data.latency_ms } }));
    } catch (e) {
      setPingResults((r) => ({ ...r, [p.id]: { state: "err", msg: String(e) } }));
    }
  };

  const startCreate = () => {
    setEditingId(null);
    setForm(EMPTY_FORM);
    setFormModels([]);
    setFetchedOptions([]);
    setEditingHasKey(false);
    setError("");
    setModelFetchError("");
    setFormOpen(true);
  };

  const startEdit = (p: ProviderRec) => {
    setEditingId(p.id);
    setForm({
      name: p.name,
      type: p.type,
      enabled: p.enabled,
      base_url: p.base_url,
      api_key: "",
      auth_header: p.auth_header,
      models: p.models,
      default_model: p.default_model,
    });
    setFormModels(p.models);
    setFetchedOptions(p.models);
    setEditingHasKey(p.has_api_key);
    setError("");
    setModelFetchError("");
    setFormOpen(true);
  };

  const fetchModels = async () => {
    setFetchingModels(true);
    setModelFetchError("");
    try {
      const data = await api<{ models: string[] }>("/admin/providers/fetch-models", key, {
        method: "POST",
        body: JSON.stringify({
          type: form.type,
          base_url: form.base_url,
          api_key: form.api_key,
          auth_header: form.auth_header,
          provider_id: editingId ?? 0,
        }),
      });
      const list = data.models ?? [];
      setFetchedOptions(list);
      setFormModels((prev) => Array.from(new Set([...prev, ...list])));
      if (list.length === 0) setModelFetchError("上游没有返回任何模型");
    } catch (e) {
      setModelFetchError(String(e));
    } finally {
      setFetchingModels(false);
    }
  };

  const submit = async () => {
    setBusy(true);
    setError("");
    const body: ProviderInput = {
      ...form,
      api_key: form.api_key.trim(),
      models: formModels,
    };
    try {
      if (editingId === null) {
        await api<ProviderRec>("/admin/providers", key, {
          method: "POST",
          body: JSON.stringify(body),
        });
      } else {
        await api<ProviderRec>(`/admin/providers/${editingId}`, key, {
          method: "PUT",
          body: JSON.stringify(body),
        });
      }
      await loadProviders();
      await loadAliases();
      setFormOpen(false);
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  };

  const toggleEnabled = async (p: ProviderRec) => {
    try {
      await api<ProviderRec>(`/admin/providers/${p.id}`, key, {
        method: "PUT",
        body: JSON.stringify({
          name: p.name,
          type: p.type,
          enabled: !p.enabled,
          base_url: p.base_url,
          api_key: "",
          auth_header: p.auth_header,
          models: p.models,
          default_model: p.default_model,
        }),
      });
      await loadProviders();
      await loadAliases();
    } catch (e) {
      setError(String(e));
    }
  };

  const remove = async (p: ProviderRec) => {
    try {
      await api<void>(`/admin/providers/${p.id}`, key, { method: "DELETE" });
      setDeleting(null);
      await loadProviders();
      await loadAliases();
    } catch (e) {
      setDeleting(null);
      setError(String(e));
    }
  };

  const pingOptions = [
    ...new Set([...providers.flatMap((p) => p.models), ...aliases.filter((a) => a.enabled).map((a) => a.alias)]),
  ].map((m) => ({ value: m, label: m }));

  const doPing = useCallback(async () => {
    if (!pingModel) return;
    setPingState({ state: "pending" });
    const pingKey =
      keys.find((k) => k.enabled && (k.models.length === 0 || k.models.includes(pingModel)))?.key ??
      keys.find((k) => k.enabled)?.key ??
      "";
    try {
      const data = await api<{ latency_ms: number; message: string; model: string }>(
        `/llm_ping?model=${encodeURIComponent(pingModel)}`,
        pingKey,
      );
      setPingState({ state: "ok", ms: data.latency_ms, detail: data.message });
    } catch (e) {
      setPingState({ state: "err", detail: e instanceof Error ? e.message : String(e) });
    }
  }, [pingModel, keys]);

  return (
    <div className="flex h-full">
      <aside className="flex w-64 shrink-0 flex-col border-r bg-card">
        <div className="flex items-center gap-2.5 px-4 pt-4 pb-3">
          <KoiLogo className="size-9 rounded-lg shadow-sm" />
          <div className="min-w-0">
            <p className="text-sm font-semibold tracking-tight">lucky-ai</p>
            <p className="text-[11px] text-muted-foreground">OpenAI 兼容 LLM 网关 · 管理台</p>
          </div>
        </div>

        <nav className="flex flex-col gap-1 px-3">
          {(
            [
              ["overview", "概览", null, Home],
              ["providers", "供应商", providers.length, Boxes],
              [
                "models",
                "模型",
                providers.reduce((n, p) => n + p.models.length, 0) + aliases.filter((a) => a.enabled).length,
                Cpu,
              ],
              ["keys", "Keys", keys.length, KeyRound],
              ["usage", "用量", null, BarChart3],
            ] as [Tab, string, number | null, LucideIcon][]
          ).map(([value, label, count, Icon]) => (
            <button
              key={value}
              type="button"
              onClick={() => {
                setTab(value);
              }}
              className={cn(
                "flex w-full items-center gap-2.5 rounded-md px-3 py-2 text-sm font-medium transition-colors",
                tab === value
                  ? "bg-accent text-foreground"
                  : "text-muted-foreground hover:bg-accent/50 hover:text-foreground",
              )}
            >
              <Icon className="size-4 shrink-0" />
              <span className="truncate">{label}</span>
              {count !== null && (
                <span
                  className={cn(
                    "ml-auto rounded-full px-1.5 py-0.5 font-mono text-[11px]",
                    tab === value ? "bg-brand/12 text-brand" : "bg-muted text-muted-foreground",
                  )}
                >
                  {count}
                </span>
              )}
            </button>
          ))}
        </nav>

        <div className="mt-auto flex flex-col gap-2 border-t px-3 py-3">
          <div className="flex items-center gap-2">
            <Button
              variant="outline"
              className="flex-1"
              onClick={() => {
                if (!pingModel && pingOptions.length > 0) setPingModel(pingOptions[0]!.value);
                setPingState({ state: "idle" });
                setPingOpen(true);
              }}
            >
              <RadioTower className="size-4" />
              Ping 网关
            </Button>
            <ThemeToggle />
            <SettingsButton gatewayKey={key} />
            <Tooltip content="退出登录">
              <Button variant="ghost" size="icon-sm" aria-label="退出登录" onClick={onLogout}>
                <LogOut />
              </Button>
            </Tooltip>
          </div>
          {gateway && (
            <div className="flex items-center gap-1.5 rounded-md border bg-muted/50 px-2 py-1.5">
              <Tooltip content={`网关地址：${gateway.base_url}`}>
                <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-muted-foreground">
                  {gateway.base_url}
                </span>
              </Tooltip>
              <CopyButton text={gateway.base_url} title="复制网关地址" className="size-5" />
            </div>
          )}
        </div>
      </aside>

      <main className="flex min-w-0 flex-1 flex-col overflow-y-auto bg-muted/40 p-6 thin-scrollbar">
        <div className={cn("mx-auto flex w-full flex-col gap-4", tab === "usage" ? "max-w-[1600px]" : "max-w-6xl")}>
          {error && (
            <div className="flex items-center gap-2 rounded-md border border-destructive/30 bg-destructive/8 px-3 py-2 text-xs text-destructive">
              <CircleAlert className="size-3.5 shrink-0" />
              <span className="break-all">{error}</span>
            </div>
          )}

          {tab === "overview" && (
            <div className="grid items-start gap-4 md:grid-cols-2">
              <Card>
                <CardHeader>
                  <CardTitle>网关连接</CardTitle>
                  <CardDescription>下游应用接入网关所需的地址；API Key 在左侧「Keys」页管理。</CardDescription>
                </CardHeader>
                <CardContent className="flex flex-col gap-3">
                  <div className="flex flex-col gap-1.5">
                    <span className="text-xs font-medium">网关地址</span>
                    <div className="flex flex-wrap items-center gap-2">
                      <code className="rounded-md bg-muted px-3 py-2 font-mono text-xs break-all">
                        {gateway?.base_url ?? window.location.origin}
                      </code>
                      <CopyButton
                        text={gateway?.base_url ?? window.location.origin}
                        title="复制网关地址"
                        className="size-7 rounded-md border border-input bg-transparent"
                      />
                    </div>
                  </div>
                  <div className="flex flex-col gap-1.5">
                    <span className="text-xs font-medium">OpenAI 地址</span>
                    <div className="flex flex-wrap items-center gap-2">
                      <code className="rounded-md bg-muted px-3 py-2 font-mono text-xs break-all">
                        {gateway?.base_url ? `${gateway.base_url}/v1` : `${window.location.origin}/v1`}
                      </code>
                      <CopyButton
                        text={gateway?.base_url ? `${gateway.base_url}/v1` : `${window.location.origin}/v1`}
                        title="复制 OpenAI 地址"
                        className="size-7 rounded-md border border-input bg-transparent"
                      />
                    </div>
                  </div>
                  <div className="flex flex-col gap-1.5">
                    <span className="text-xs font-medium">鉴权</span>
                    {gateway?.allow_anonymous ? (
                      <span className="rounded-md bg-muted px-3 py-2 text-xs text-muted-foreground">
                        网关已开启匿名访问（allow_anonymous = true），无需 API Key，按 Key 的模型限制不生效。
                      </span>
                    ) : (
                      <span className="rounded-md bg-muted px-3 py-2 text-xs text-muted-foreground">
                        请求需携带有效 API Key；在「Keys」页创建和管理，每个 Key 可单独配置可用模型。
                      </span>
                    )}
                  </div>
                  <div className="flex flex-col gap-1.5">
                    <span className="text-xs font-medium">快速开始</span>
                    <pre className="rounded-md bg-muted px-3 py-2.5 font-mono text-[11px] leading-relaxed break-all whitespace-pre-wrap">
                      {`curl ${gateway?.base_url ?? window.location.origin}/v1/chat/completions \\
  -H "Content-Type: application/json"${
    gateway?.allow_anonymous
      ? ""
      : ` \\
  -H "Authorization: Bearer <Key>"`
  } \\
  -d '{"model": "${providers.flatMap((p) => p.models)[0] ?? aliases.find((a) => a.enabled)?.alias ?? "<模型名>"}", "messages": [{"role": "user", "content": "你好"}]}'`}
                    </pre>
                  </div>
                </CardContent>
              </Card>
              <Card>
                <CardHeader>
                  <CardTitle>接口</CardTitle>
                  <CardDescription>网关对外的全部端点。</CardDescription>
                </CardHeader>
                <CardContent>
                  <ul className="flex flex-col gap-2 text-sm">
                    <li className="flex flex-wrap items-center gap-2">
                      <Badge className="w-16 justify-center">POST</Badge>
                      <code className="font-mono text-xs">/v1/chat/completions</code>
                      <span className="text-muted-foreground">对话补全（流式 / 非流式）</span>
                    </li>
                    <li className="flex flex-wrap items-center gap-2">
                      <Badge className="w-16 justify-center">GET</Badge>
                      <code className="font-mono text-xs">/v1/models</code>
                      <span className="text-muted-foreground">模型列表</span>
                    </li>
                    <li className="flex flex-wrap items-center gap-2">
                      <Badge className="w-16 justify-center">GET</Badge>
                      <code className="font-mono text-xs">/llm_ping</code>
                      <span className="text-muted-foreground">上游连通性探测</span>
                    </li>
                  </ul>
                </CardContent>
              </Card>
            </div>
          )}

          {tab === "providers" && (
            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-4">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div>
                    <CardTitle>供应商</CardTitle>
                    <CardDescription>保存即热生效，数据持久化在网关 SQLite；密钥写入后不再回显。</CardDescription>
                  </div>
                  <Button onClick={startCreate}>
                    <Plus className="size-4" />
                    添加供应商
                  </Button>
                </div>
              </CardHeader>
              <CardContent className="px-0">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="border-b text-left text-xs text-muted-foreground">
                      <th className="px-6 py-2.5 font-medium">名称</th>
                      <th className="px-3 py-2.5 font-medium">类型</th>
                      <th className="px-3 py-2.5 font-medium">模型</th>
                      <th className="px-3 py-2.5 font-medium">密钥</th>
                      <th className="px-3 py-2.5 text-right font-medium">并发</th>
                      <th className="px-3 py-2.5 font-medium">状态</th>
                      <th className="px-6 py-2.5 text-right font-medium">操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    {providers.map((p) => (
                      <tr key={p.id} className="border-b transition-colors last:border-b-0 hover:bg-muted/40">
                        <td className="px-6 py-3">
                          <div className="flex items-center gap-2">
                            <span className="font-medium">{p.name}</span>
                            {p.default_model && (
                              <Badge variant="outline" className="border-dashed">
                                默认 {p.default_model}
                              </Badge>
                            )}
                          </div>
                          <div className="mt-0.5 truncate font-mono text-xs text-muted-foreground">{p.base_url}</div>
                          {(() => {
                            const pr = pingResults[p.id];
                            if (!pr) return null;
                            return (
                              <div className="mt-1 text-[11px]">
                                {pr.state === "pending" ? (
                                  <span className="text-muted-foreground">探测中…</span>
                                ) : pr.state === "ok" ? (
                                  <span className="flex items-center gap-1 text-emerald-600">
                                    <CircleCheck className="size-3" />
                                    {pr.ms}ms
                                  </span>
                                ) : (
                                  <Tooltip content={pr.msg}>
                                    <span className="flex flex-col gap-0.5 text-destructive">
                                      <span className="flex items-center gap-1">
                                        <CircleAlert className="size-3 shrink-0" />
                                        探测失败
                                      </span>
                                      <span className="line-clamp-2 break-all font-mono text-[11px] leading-snug text-destructive/80">
                                        {pr.msg}
                                      </span>
                                    </span>
                                  </Tooltip>
                                )}
                              </div>
                            );
                          })()}
                        </td>
                        <td className="px-3 py-3">
                          <Badge variant="secondary" className="font-mono">
                            {p.type}
                          </Badge>
                        </td>
                        <td className="px-3 py-3">
                          <div className="flex max-w-64 flex-wrap items-center gap-1">
                            {(expandedModels.has(p.id) ? p.models : p.models.slice(0, 4)).map((m) => (
                              <Badge key={m} variant="outline" className="font-mono text-[11px]">
                                {m}
                              </Badge>
                            ))}
                            {p.models.length > 4 && (
                              <button
                                type="button"
                                onClick={() => toggleModels(p.id)}
                                className="rounded-full border border-dashed border-input px-2 py-0.5 font-mono text-[11px] text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                              >
                                {expandedModels.has(p.id) ? "收起" : `+${p.models.length - 4}`}
                              </button>
                            )}
                            {p.models.length === 0 && <span className="text-xs text-muted-foreground">—</span>}
                          </div>
                        </td>
                        <td className="px-3 py-3">
                          {p.has_api_key ? (
                            <Badge variant="success">已设置</Badge>
                          ) : (
                            <Badge variant="warning">未设置</Badge>
                          )}
                        </td>
                        <td className="px-3 py-3 text-right">
                          {concurrency[p.name] ? (
                            <span className="inline-flex min-w-6 items-center justify-center rounded-md bg-brand/10 px-1.5 py-0.5 font-mono text-xs font-semibold text-brand tabular-nums">
                              {concurrency[p.name]}
                            </span>
                          ) : (
                            <span className="text-xs text-muted-foreground tabular-nums">0</span>
                          )}
                        </td>
                        <td className="px-3 py-3">
                          <Switch
                            checked={p.enabled}
                            onCheckedChange={() => void toggleEnabled(p)}
                            aria-label={`切换 ${p.name} 启用状态`}
                          />
                        </td>
                        <td className="px-6 py-3">
                          <div className="flex items-center justify-end gap-1">
                            <Tooltip content={`探测 ${p.name}（/llm_ping?provider=）`}>
                              <Button
                                variant="ghost"
                                size="icon-sm"
                                aria-label="探测"
                                onClick={() => void probeProvider(p)}
                              >
                                <RadioTower className="size-3.5" />
                              </Button>
                            </Tooltip>
                            <Button variant="ghost" size="icon-sm" aria-label="编辑" onClick={() => startEdit(p)}>
                              <Pencil className="size-3.5" />
                            </Button>
                            <Button
                              variant="destructive-ghost"
                              size="icon-sm"
                              aria-label="删除"
                              onClick={() => setDeleting(p)}
                            >
                              <Trash2 className="size-3.5" />
                            </Button>
                          </div>
                        </td>
                      </tr>
                    ))}
                    {providers.length === 0 && (
                      <tr>
                        <td colSpan={6} className="px-6 py-10 text-center text-sm text-muted-foreground">
                          还没有供应商，点击右上角「添加供应商」创建第一个。
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </CardContent>
            </Card>
          )}

          {tab === "models" && (
            <ModelsPanel
              gatewayKey={key}
              providers={providers}
              aliases={aliases}
              onAliasesChanged={() => void loadAliases()}
            />
          )}

          {tab === "keys" && (
            <KeysPanel
              gatewayKey={key}
              keys={keys}
              providers={providers}
              aliases={aliases}
              onChanged={() => void loadKeys()}
            />
          )}

          {tab === "usage" && <UsagePanel gatewayKey={key} providers={providers} keys={keys} />}
        </div>
      </main>

      <Dialog
        open={formOpen}
        onOpenChange={setFormOpen}
        title={editingId === null ? "添加供应商" : `编辑供应商 #${editingId}`}
        description="字段与网关 admin 接口一一对应；保存后立即生效。"
        className="max-w-2xl max-h-[95vh]"
        footer={
          <>
            <Button variant="ghost" onClick={() => setFormOpen(false)} disabled={busy}>
              取消
            </Button>
            <Button onClick={() => void submit()} disabled={busy || !form.name.trim()}>
              {busy ? "保存中…" : "保存"}
            </Button>
          </>
        }
      >
        <div className="grid grid-cols-2 gap-4">
          <label className="flex flex-col gap-1.5 text-xs font-medium">
            名称
            <Input
              value={form.name}
              onChange={(e) => setForm({ ...form, name: e.target.value })}
              placeholder="如 deepseek"
            />
          </label>
          <label className="flex flex-col gap-1.5 text-xs font-medium">
            类型
            <Select
              value={form.type}
              onValueChange={(value) => setForm({ ...form, type: value })}
              options={types.map((t) => ({ value: t, label: t }))}
            />
          </label>
          <label className="col-span-2 flex flex-col gap-1.5 text-xs font-medium">
            Base URL
            <Input
              value={form.base_url}
              onChange={(e) => setForm({ ...form, base_url: e.target.value })}
              placeholder="如 https://api.deepseek.com"
              className="font-mono"
            />
          </label>
          <label className="col-span-2 flex flex-col gap-1.5 text-xs font-medium">
            API Key
            <div className="relative">
              <Tooltip
                content={editingId !== null && editingHasKey && !form.api_key ? "已设置：留空保持不变，输入即替换" : ""}
              >
                <Input
                  type="password"
                  value={form.api_key}
                  onChange={(e) => setForm({ ...form, api_key: e.target.value })}
                  onFocus={() => setKeyFocused(true)}
                  onBlur={() => setKeyFocused(false)}
                  placeholder={editingId !== null ? "" : "上游密钥"}
                />
              </Tooltip>
              {editingHasKey && !form.api_key && !keyFocused && (
                <span className="pointer-events-none absolute inset-y-0 left-3 flex items-center text-xs tracking-[0.2em] text-foreground/70 select-none">
                  •••••••••
                </span>
              )}
            </div>
          </label>
          <label className="col-span-2 flex flex-col gap-1.5 text-xs font-medium">
            模型
            <div className="flex gap-2">
              <div className="flex-1">
                <ModelSelect value={formModels} onChange={setFormModels} options={fetchedOptions} />
              </div>
              <Tooltip content={form.base_url.trim() ? "从上游自动拉取模型列表，并自动勾选" : "先填写 Base URL"}>
                <span className="inline-flex shrink-0 self-start">
                  <Button
                    type="button"
                    variant="outline"
                    onClick={() => void fetchModels()}
                    disabled={fetchingModels || !form.base_url.trim()}
                  >
                    {fetchingModels ? <RefreshCw className="size-4 animate-spin" /> : <ListChecks className="size-4" />}
                    {fetchingModels ? "获取中…" : "获取模型"}
                  </Button>
                </span>
              </Tooltip>
            </div>
            {modelFetchError && (
              <span className="flex items-start gap-1 break-all text-[11px] leading-relaxed text-destructive">
                <CircleAlert className="mt-0.5 size-3 shrink-0" />
                <span>{modelFetchError}</span>
              </span>
            )}
          </label>
          <label className="flex flex-col gap-1.5 text-xs font-medium">
            默认模型（可选）
            <Select
              value={form.default_model}
              onValueChange={(v) => setForm({ ...form, default_model: v })}
              options={[
                { value: "", label: "不设置（默认用列表第一个）" },
                ...formModels.map((m) => ({ value: m, label: m })),
              ]}
              placeholder="从已选模型中选一个"
            />
          </label>
          <label className="flex items-center justify-between rounded-md border px-3 py-2 text-xs font-medium">
            启用
            <Switch
              checked={form.enabled}
              onCheckedChange={(checked) => setForm({ ...form, enabled: checked })}
              aria-label="启用"
            />
          </label>
        </div>
      </Dialog>

      <Dialog
        open={pingOpen}
        onOpenChange={setPingOpen}
        title="Ping 网关"
        description="选择一个网关模型，发起一次上游连通性探测（真实模型与启用别名均可选）。"
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setPingOpen(false)} disabled={pingState.state === "pending"}>
              取消
            </Button>
            <Button onClick={() => void doPing()} disabled={!pingModel || pingState.state === "pending"}>
              {pingState.state === "pending" ? "探测中…" : "发起探测"}
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-4">
          <label className="flex flex-col gap-1.5 text-xs font-medium">
            模型
            <Select value={pingModel} onValueChange={setPingModel} options={pingOptions} aria-label="探测模型" />
          </label>
          {pingState.state === "ok" && (
            <div className="rounded-md border border-emerald-600/30 bg-emerald-600/10 px-3 py-2 text-xs">
              <span className="flex items-center gap-1 font-medium text-emerald-700 dark:text-emerald-400">
                <CircleCheck className="size-3.5 shrink-0" />
                连通 · {pingState.ms}ms
              </span>
              {pingState.detail && <p className="mt-1 break-all text-muted-foreground">回复：{pingState.detail}</p>}
            </div>
          )}
          {pingState.state === "err" && (
            <div className="rounded-md border border-destructive/30 bg-destructive/8 px-3 py-2 text-xs text-destructive">
              <span className="flex items-start gap-1">
                <CircleAlert className="mt-0.5 size-3.5 shrink-0" />
                <span className="break-all">{pingState.detail}</span>
              </span>
            </div>
          )}
        </div>
      </Dialog>

      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => {
          if (!open) setDeleting(null);
        }}
        title={`删除供应商 ${deleting?.name ?? ""}？`}
        description={`其声明的模型（${(deleting?.models ?? []).join(", ") || "无"}）将立即从 /v1/models 下线。`}
        confirmLabel="删除"
        onConfirm={() => {
          if (deleting) void remove(deleting);
        }}
      />
    </div>
  );
}
