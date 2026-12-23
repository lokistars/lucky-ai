import { CircleAlert, LogIn } from "lucide-react";
import { type FormEvent, useState } from "react";

import { ThemeToggle } from "@/components/core/theme-toggle";
import { KoiLogo } from "@/components/koi-logo";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { api } from "@/lib/api";

export function LoginScreen({ onLogin }: { onLogin: (token: string) => void }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    if (!username.trim() || !password) {
      setError("请输入账号和密码");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const data = await api<{ token: string }>("/admin/auth/login", "", {
        method: "POST",
        body: JSON.stringify({ username: username.trim(), password }),
      });
      onLogin(data.token);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="relative flex min-h-full items-center justify-center bg-muted/40 p-4">
      <div className="absolute top-3 right-3">
        <ThemeToggle />
      </div>
      <Card className="w-full max-w-sm shadow-lg">
        <CardHeader>
          <div className="flex items-center gap-3">
            <KoiLogo className="size-10 shrink-0 rounded-lg shadow-sm" />
            <div className="min-w-0">
              <CardTitle className="text-base">登录 lucky-ai 管理台</CardTitle>
              <CardDescription className="mt-1 text-xs">OpenAI 兼容 LLM 网关</CardDescription>
            </div>
          </div>
        </CardHeader>
        <CardContent>
          <form onSubmit={(e) => void submit(e)} className="flex flex-col gap-4">
            {error && (
              <div className="flex items-start gap-1.5 rounded-md border border-destructive/30 bg-destructive/8 px-3 py-2 text-xs text-destructive">
                <CircleAlert className="mt-0.5 size-3.5 shrink-0" />
                <span className="break-all">{error}</span>
              </div>
            )}
            <label className="flex flex-col gap-1.5 text-xs font-medium">
              账号
              <Input
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                autoComplete="username"
                placeholder="请输入账号"
                autoFocus
                disabled={busy}
              />
            </label>
            <label className="flex flex-col gap-1.5 text-xs font-medium">
              密码
              <Input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                autoComplete="current-password"
                placeholder="请输入密码"
                disabled={busy}
              />
            </label>
            <Button type="submit" disabled={busy || !username.trim() || !password}>
              <LogIn className="size-4" />
              {busy ? "登录中…" : "登录"}
            </Button>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}
