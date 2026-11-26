import React, { useEffect, useState } from "react"
import {
  Activity,
  Bell,
  CheckCircle2,
  Copy,
  FileText,
  FlaskConical,
  KeyRound,
  LayoutDashboard,
  Lock,
  LogOut,
  Mail,
  Menu,
  Moon,
  Plus,
  RefreshCw,
  Server,
  ShieldCheck,
  Smartphone,
  Sparkles,
  Sun,
  UserCheck,
  X,
  XCircle,
  Zap,
} from "lucide-react"
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  Input,
  Label,
} from "./components/ui/primitives"
import { ThreeSecurityOrb } from "./components/ThreeSecurityOrb"

interface UserInfo {
  email: string
  name: string
  role: "super_admin" | "demo"
  permissions: string[]
}

interface AppRecord {
  namespace: string
  name: string
  allowed_channels: string[]
  is_active: boolean
}

interface StatsInfo {
  appsCount: number
  providers: Record<string, string>
  otpTTLSeconds: number
  maxAttempts: number
  maxSendsPerHour: number
  resendCooldown: number
}

interface LogRow {
  otpId: string
  namespace: string
  identifierHash: string
  channel: string
  purpose: string
  status: string
  provider: string
  errorMessage?: string
  sentAt: string
}

interface AlertsInfo {
  redis: string
  smsProvider: string
  emailProvider: string
  telegramConfigured: boolean
  rules: { name: string; condition: string; severity: string; state: string }[]
}

type NavKey = "overview" | "sandbox" | "logs" | "apps" | "alerts" | "profile"

export default function App() {
  const [dark, setDark] = useState<boolean>(() => {
    const saved = localStorage.getItem("otp_theme")
    if (saved) return saved === "dark"
    return window.matchMedia?.("(prefers-color-scheme: dark)").matches ?? false
  })

  useEffect(() => {
    document.documentElement.classList.toggle("dark", dark)
    localStorage.setItem("otp_theme", dark ? "dark" : "light")
  }, [dark])

  const [user, setUser] = useState<UserInfo | null>(null)
  const [sessionExp, setSessionExp] = useState<number | null>(null)
  const [loading, setLoading] = useState(true)
  const [nav, setNav] = useState<NavKey>("overview")
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false)

  // Login & Forgot Password
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [loginErr, setLoginErr] = useState("")
  const [forgotMode, setForgotMode] = useState<"none" | "request" | "reset">("none")
  const [resetEmail, setResetEmail] = useState("")
  const [resetOTP, setResetOTP] = useState("")
  const [resetNewPass, setResetNewPass] = useState("")
  const [resetMsg, setResetMsg] = useState("")

  // Apps & Stats
  const [apps, setApps] = useState<AppRecord[]>([])
  const [stats, setStats] = useState<StatsInfo | null>(null)
  const [newNs, setNewNs] = useState("")
  const [newName, setNewName] = useState("")
  const [secretBanner, setSecretBanner] = useState("")

  // Logs & Alerts
  const [logs, setLogs] = useState<LogRow[]>([])
  const [logStatusFilter, setLogStatusFilter] = useState("")
  const [alerts, setAlerts] = useState<AlertsInfo | null>(null)
  const [alertTestMsg, setAlertTestMsg] = useState("")

  // Profile Change Password
  const [curPass, setCurPass] = useState("")
  const [nextPass, setNextPass] = useState("")
  const [passMsg, setPassMsg] = useState("")

  // Sandbox
  const [sbNamespace, setSbNamespace] = useState("sandbox")
  const [sbChannel, setSbChannel] = useState<"sms" | "email">("sms")
  const [sbIdentifier, setSbIdentifier] = useState("+919876543210")
  const [sbPurpose, setSbPurpose] = useState("login")
  const [sbDeliver, setSbDeliver] = useState(false)
  const [sbSendResult, setSbSendResult] = useState<Record<string, any> | null>(null)
  const [sbOtpID, setSbOtpID] = useState("")
  const [sbOtpInput, setSbOtpInput] = useState("")
  const [sbVerifyResult, setSbVerifyResult] = useState<Record<string, any> | null>(null)
  const [sbBusy, setSbBusy] = useState(false)

  const hasPerm = (p: string) => Boolean(user?.permissions.includes(p))

  const ThemeToggle = () => (
    <Button
      type="button"
      variant="outline"
      size="sm"
      aria-label={dark ? "Switch to Light Theme" : "Switch to Dark Theme"}
      onClick={() => setDark((d) => !d)}
      title={dark ? "Switch to Light Theme" : "Switch to Dark Theme"}
    >
      {dark ? <Sun className="h-3.5 w-3.5 text-amber-400" /> : <Moon className="h-3.5 w-3.5 text-slate-600" />}
      <span className="hidden sm:inline">{dark ? "Light" : "Dark"}</span>
    </Button>
  )

  async function api(path: string, opts: RequestInit = {}) {
    return fetch(`/admin/api/v1${path}`, {
      credentials: "include",
      headers: { "Content-Type": "application/json", ...(opts.headers || {}) },
      ...opts,
    })
  }

  useEffect(() => {
    api("/auth/me")
      .then(async (r) => {
        if (r.ok) {
          const data = await r.json()
          setUser(data.user)
          setSessionExp(data.expiresAt || null)
          loadAll()
        }
      })
      .finally(() => setLoading(false))
  }, [])

  async function loadAll() {
    const [appsRes, statsRes, logsRes, alertsRes] = await Promise.all([
      api("/apps"),
      api("/stats"),
      api("/logs"),
      api("/alerts"),
    ])
    if (appsRes.ok) setApps((await appsRes.json()).apps || [])
    if (statsRes.ok) setStats(await statsRes.json())
    if (logsRes.ok) setLogs((await logsRes.json()).logs || [])
    if (alertsRes.ok) setAlerts(await alertsRes.json())
  }

  async function loadLogs(status = logStatusFilter) {
    const q = status ? `?status=${encodeURIComponent(status)}` : ""
    const r = await api(`/logs${q}`)
    if (r.ok) setLogs((await r.json()).logs || [])
  }

  async function handleLogin(e: React.FormEvent) {
    e.preventDefault()
    setLoginErr("")
    const r = await api("/auth/login", {
      method: "POST",
      body: JSON.stringify({ email, password }),
    })
    const data = await r.json()
    if (!r.ok) {
      setLoginErr(data.message || "Invalid credentials")
      return
    }
    setUser(data.user)
    loadAll()
  }

  async function handleForgot(e: React.FormEvent) {
    e.preventDefault()
    setResetMsg("")
    const r = await api("/auth/forgot", {
      method: "POST",
      body: JSON.stringify({ email: resetEmail }),
    })
    const data = await r.json()
    setResetMsg(data.message + (data.devResetOtpPreview ? ` (Dev OTP: ${data.devResetOtpPreview})` : ""))
    if (r.ok) setForgotMode("reset")
  }

  async function handleReset(e: React.FormEvent) {
    e.preventDefault()
    setResetMsg("")
    const r = await api("/auth/reset", {
      method: "POST",
      body: JSON.stringify({ email: resetEmail, otp: resetOTP, newPassword: resetNewPass }),
    })
    const data = await r.json()
    setResetMsg(data.message || data.error)
    if (r.ok) {
      setTimeout(() => {
        setForgotMode("none")
        setResetOTP("")
        setResetNewPass("")
      }, 1200)
    }
  }

  async function handleLogout() {
    await api("/auth/logout", { method: "POST" })
    setUser(null)
    setSbSendResult(null)
    setSbVerifyResult(null)
    setSecretBanner("")
  }

  async function handleChangePassword(e: React.FormEvent) {
    e.preventDefault()
    setPassMsg("")
    const r = await api("/auth/password", {
      method: "POST",
      body: JSON.stringify({ currentPassword: curPass, newPassword: nextPass }),
    })
    const data = await r.json()
    setPassMsg(data.message || data.error)
    if (r.ok) {
      setCurPass("")
      setNextPass("")
    }
  }

  async function handleCreateApp(e: React.FormEvent) {
    e.preventDefault()
    const r = await api("/apps", {
      method: "POST",
      body: JSON.stringify({ namespace: newNs.trim(), name: newName.trim() }),
    })
    const data = await r.json()
    if (r.ok) {
      setSecretBanner(`App "${data.namespace}" created. Save this secret (shown ONCE): ${data.secret}`)
      setNewNs("")
      setNewName("")
      loadAll()
    } else {
      alert(data.message || data.error)
    }
  }

  async function handleToggleApp(ns: string, is_active: boolean) {
    const r = await api(`/apps/${ns}`, { method: "PATCH", body: JSON.stringify({ is_active }) })
    if (r.ok) loadAll()
  }

  async function handleRotate(ns: string) {
    if (!confirm(`Rotate secret for "${ns}"? Existing calls using the old secret will fail immediately.`)) return
    const r = await api(`/apps/${ns}/rotate`, { method: "POST" })
    const data = await r.json()
    if (r.ok) {
      setSecretBanner(`New secret for "${ns}" (shown ONCE): ${data.secret}`)
    }
  }

  async function handleSandboxSend(e: React.FormEvent) {
    e.preventDefault()
    setSbBusy(true)
    setSbVerifyResult(null)
    try {
      const r = await api("/sandbox/send", {
        method: "POST",
        body: JSON.stringify({
          namespace: sbNamespace,
          channel: sbChannel,
          identifier: sbIdentifier,
          purpose: sbPurpose,
          deliver: sbDeliver,
        }),
      })
      const data = await r.json()
      setSbSendResult(data)
      if (data.otpId) setSbOtpID(data.otpId)
      if (data.sandboxOtpPreview) setSbOtpInput(data.sandboxOtpPreview)
      loadLogs()
    } finally {
      setSbBusy(false)
    }
  }

  async function handleSandboxVerify(e: React.FormEvent) {
    e.preventDefault()
    setSbBusy(true)
    try {
      const r = await api("/sandbox/verify", {
        method: "POST",
        body: JSON.stringify({ namespace: sbNamespace, otpId: sbOtpID, otp: sbOtpInput }),
      })
      setSbVerifyResult(await r.json())
      loadLogs()
    } finally {
      setSbBusy(false)
    }
  }

  async function handleTestAlert() {
    setAlertTestMsg("")
    const r = await api("/alerts/test", { method: "POST" })
    const data = await r.json()
    setAlertTestMsg(data.message || data.error)
  }

  if (loading) {
    return (
      <div className="min-h-screen flex items-center justify-center text-sm text-muted-foreground">
        Loading Control Panel...
      </div>
    )
  }

  if (!user) {
    return (
      <div className="min-h-screen grid lg:grid-cols-2 bg-card">
        <div className="flex flex-col justify-between p-6 sm:p-8">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-2.5">
              <div className="h-9 w-9 rounded-lg bg-primary text-primary-foreground flex items-center justify-center shadow-sm">
                <ShieldCheck className="h-5 w-5" />
              </div>
              <div>
                <h1 className="text-lg font-bold tracking-tight">OTP Service</h1>
                <p className="text-xs text-muted-foreground">Control Panel Login</p>
              </div>
            </div>
            <ThemeToggle />
          </div>

          <div className="w-full max-w-md mx-auto space-y-6 my-auto py-8">
            {forgotMode === "none" ? (
              <>
                <div className="space-y-1">
                  <h2 className="text-2xl font-bold">Welcome back</h2>
                  <p className="text-sm text-muted-foreground">
                    Sign in to manage client apps, keys, logs, and test OTP delivery.
                  </p>
                </div>

                <form onSubmit={handleLogin} className="space-y-4">
                  <div className="space-y-1.5">
                    <Label htmlFor="email">Email address</Label>
                    <Input
                      id="email"
                      type="email"
                      autoComplete="email"
                      className="h-10"
                      placeholder="admin@otp.local"
                      value={email}
                      onChange={(e) => setEmail(e.target.value)}
                      required
                    />
                  </div>
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between">
                      <Label htmlFor="password">Password</Label>
                      <button
                        type="button"
                        onClick={() => {
                          setForgotMode("request")
                          setResetMsg("")
                        }}
                        className="text-xs text-primary hover:underline"
                      >
                        Forgot password?
                      </button>
                    </div>
                    <Input
                      id="password"
                      type="password"
                      autoComplete="current-password"
                      className="h-10"
                      placeholder="••••••••"
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                      required
                    />
                  </div>
                  {loginErr && (
                    <p className="text-xs text-red-500 bg-red-500/10 border border-red-500/30 rounded-md px-3 py-2">
                      {loginErr}
                    </p>
                  )}
                  <Button type="submit" className="w-full h-10 font-semibold">
                    Log in
                  </Button>
                </form>

                <div className="pt-4 border-t space-y-2.5">
                  <p className="text-xs font-medium text-muted-foreground">Try Read-Only Sandbox</p>
                  <Button
                    type="button"
                    variant="outline"
                    className="w-full"
                    onClick={() => {
                      setEmail("demo@otp.local")
                      setPassword("Demo@123456")
                    }}
                  >
                    <Sparkles className="h-3.5 w-3.5 text-primary" /> Fill Demo User (demo@otp.local)
                  </Button>
                </div>
              </>
            ) : (
              <div className="space-y-4">
                <div className="space-y-1">
                  <h2 className="text-xl font-bold">Reset Super Admin Password</h2>
                  <p className="text-xs text-muted-foreground">
                    {forgotMode === "request"
                      ? "Enter your Super Admin email to receive a 6-digit reset OTP."
                      : "Enter the 6-digit OTP and your new password (min 12 characters)."}
                  </p>
                </div>

                {forgotMode === "request" ? (
                  <form onSubmit={handleForgot} className="space-y-3">
                    <div className="space-y-1.5">
                      <Label>Super Admin Email</Label>
                      <Input
                        type="email"
                        placeholder="admin@otp.local"
                        value={resetEmail}
                        onChange={(e) => setResetEmail(e.target.value)}
                        required
                      />
                    </div>
                    <Button type="submit" className="w-full">Send Reset OTP</Button>
                  </form>
                ) : (
                  <form onSubmit={handleReset} className="space-y-3">
                    <div className="space-y-1.5">
                      <Label>6-Digit Reset OTP</Label>
                      <Input
                        className="font-mono tracking-widest"
                        placeholder="000000"
                        value={resetOTP}
                        onChange={(e) => setResetOTP(e.target.value)}
                        required
                      />
                    </div>
                    <div className="space-y-1.5">
                      <Label>New Password (min 12 chars)</Label>
                      <Input
                        type="password"
                        value={resetNewPass}
                        onChange={(e) => setResetNewPass(e.target.value)}
                        required
                      />
                    </div>
                    <Button type="submit" className="w-full">Confirm Password Reset</Button>
                  </form>
                )}

                {resetMsg && (
                  <p className="text-xs text-primary bg-primary/10 border border-primary/30 rounded-md px-3 py-2">
                    {resetMsg}
                  </p>
                )}

                <Button type="button" variant="ghost" size="sm" onClick={() => setForgotMode("none")}>
                  ← Back to Login
                </Button>
              </div>
            )}
          </div>

          <p className="text-xs text-muted-foreground text-center">
            Self-hosted Go + Redis OTP Gateway
          </p>
        </div>

        {/* Right Brand Panel with Interactive Three.js 3D Security Core */}
        <div className="relative hidden lg:flex flex-col justify-between p-12 bg-gradient-to-br from-[#2F1C6A] via-[#4C28A8] to-[#673DE6] text-white overflow-hidden">
          <div className="absolute inset-0 opacity-85 pointer-events-auto">
            <ThreeSecurityOrb />
          </div>
          <div className="relative z-10 inline-flex items-center gap-2 bg-white/10 backdrop-blur-md border border-white/20 rounded-full px-3 py-1 text-xs w-fit">
            <Zap className="h-3.5 w-3.5 text-emerald-300" /> Self-Hosted • Zero Per-OTP Markup
          </div>
          <div className="relative z-10 space-y-4 max-w-md pointer-events-none">
            <h2 className="text-3xl font-bold leading-tight drop-shadow-sm">
              Your own private OTP gateway for every app you ship.
            </h2>
            <p className="text-sm text-indigo-100/90 leading-relaxed">
              Built on Go + Redis atomic Lua scripts with HMAC-SHA256 key isolation, automatic SMS failover, and full RBAC control.
            </p>
          </div>
          <div className="relative z-10 grid grid-cols-3 gap-4 pt-6 border-t border-white/15 text-xs pointer-events-none">
            <div><div className="text-lg font-bold">~25 MB</div><div className="text-indigo-200">Idle Memory</div></div>
            <div><div className="text-lg font-bold">&lt; 5 ms</div><div className="text-indigo-200">Redis Check</div></div>
            <div><div className="text-lg font-bold">90%+</div><div className="text-indigo-200">Cost Saved</div></div>
          </div>
        </div>
      </div>
    )
  }

  const navItems: { key: NavKey; label: string; icon: React.ReactNode }[] = [
    { key: "overview", label: "Dashboard", icon: <LayoutDashboard className="h-4 w-4" /> },
    { key: "sandbox", label: "OTP Test Sandbox", icon: <FlaskConical className="h-4 w-4" /> },
    { key: "logs", label: "Audit Logs", icon: <FileText className="h-4 w-4" /> },
    { key: "apps", label: "Apps & API Keys", icon: <KeyRound className="h-4 w-4" /> },
    { key: "alerts", label: "Alerts & Health", icon: <Bell className="h-4 w-4" /> },
    { key: "profile", label: "Profile & Roles", icon: <UserCheck className="h-4 w-4" /> },
  ]

  const SidebarContent = () => (
    <>
      <div>
        <div className="h-14 px-4 flex items-center justify-between border-b">
          <div className="flex items-center gap-2.5">
            <div className="h-8 w-8 rounded-xl bg-primary text-primary-foreground flex items-center justify-center shadow-sm">
              <ShieldCheck className="h-4 w-4" />
            </div>
            <div>
              <div className="font-bold text-sm leading-none">OTP Service</div>
              <div className="text-[11px] text-muted-foreground mt-0.5">Control Panel</div>
            </div>
          </div>
          <button
            type="button"
            aria-label="Close navigation menu"
            className="md:hidden p-1 rounded-lg text-muted-foreground hover:bg-secondary"
            onClick={() => setMobileMenuOpen(false)}
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <nav aria-label="Main navigation" className="p-2.5 space-y-1">
          {navItems.map((item) => {
            const active = nav === item.key
            return (
              <button
                key={item.key}
                type="button"
                aria-current={active ? "page" : undefined}
                onClick={() => {
                  setNav(item.key)
                  setMobileMenuOpen(false)
                }}
                className={`w-full flex items-center gap-2.5 px-3 py-2 rounded-xl text-xs font-medium transition-all ${
                  active
                    ? "bg-primary text-primary-foreground shadow-sm"
                    : "text-muted-foreground hover:bg-secondary hover:text-foreground"
                }`}
              >
                {item.icon}
                {item.label}
              </button>
            )
          })}
        </nav>
      </div>

      <div className="p-2.5 border-t space-y-2">
        <button
          type="button"
          onClick={() => {
            setNav("profile")
            setMobileMenuOpen(false)
          }}
          className="w-full text-left px-2.5 py-2 rounded-xl bg-secondary/60 border hover:bg-secondary transition-colors"
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-semibold truncate">{user.name}</span>
            <Badge variant={user.role === "super_admin" ? "default" : "secondary"}>
              {user.role === "super_admin" ? "Super Admin" : "Demo"}
            </Badge>
          </div>
          <div className="text-[11px] text-muted-foreground truncate mt-0.5">{user.email}</div>
        </button>
        <Button type="button" variant="outline" size="sm" className="w-full rounded-xl" onClick={handleLogout}>
          <LogOut className="h-3.5 w-3.5" /> Sign Out
        </Button>
      </div>
    </>
  )

  return (
    <div className="h-screen overflow-hidden flex gap-3 sm:gap-4 p-2.5 sm:p-4 bg-background">
      {/* Desktop Floating Deck Sidebar */}
      <aside className="hidden md:flex w-60 shrink-0 rounded-2xl border bg-card/95 backdrop-blur-xl shadow-lg flex-col justify-between overflow-hidden">
        <SidebarContent />
      </aside>

      {/* Mobile Floating Drawer */}
      {mobileMenuOpen && (
        <div className="fixed inset-0 z-50 md:hidden flex p-3 bg-black/50 backdrop-blur-sm">
          <aside className="w-64 rounded-2xl border bg-card shadow-2xl flex flex-col justify-between overflow-hidden">
            <SidebarContent />
          </aside>
          <div className="flex-1" onClick={() => setMobileMenuOpen(false)} />
        </div>
      )}

      {/* Main Content */}
      <div className="flex-1 flex flex-col min-w-0 min-h-0 gap-3 sm:gap-4">
        <header className="h-14 shrink-0 rounded-2xl border bg-card/95 backdrop-blur-xl shadow-sm px-4 sm:px-6 flex items-center justify-between gap-2">
          <div className="flex items-center gap-2.5 min-w-0">
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="md:hidden px-2"
              aria-label="Open navigation menu"
              onClick={() => setMobileMenuOpen(true)}
            >
              <Menu className="h-4 w-4" />
            </Button>
            <h1 className="text-sm font-bold truncate">
              {navItems.find((n) => n.key === nav)?.label}
            </h1>
          </div>
          <div className="flex items-center gap-2">
            <span className="hidden sm:inline-flex items-center gap-1.5 text-xs font-medium text-emerald-600 dark:text-emerald-400 bg-emerald-500/10 border border-emerald-500/30 px-2.5 py-1 rounded-full">
              <span className="h-2 w-2 rounded-full bg-emerald-500 animate-pulse" />
              Gateway Online
            </span>
            <ThemeToggle />
            <Button type="button" size="sm" className="rounded-xl" onClick={() => setNav("sandbox")}>
              <FlaskConical className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">Test OTP</span>
            </Button>
          </div>
        </header>

        <main className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-4">
          {/* OVERVIEW */}
          {nav === "overview" && (
            <div className="space-y-4">
              <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
                <Card>
                  <CardContent className="p-5 flex items-center justify-between">
                    <div>
                      <p className="text-xs font-medium text-muted-foreground">Registered Apps</p>
                      <p className="text-2xl font-bold mt-1">{apps.length}</p>
                    </div>
                    <div className="h-10 w-10 rounded-lg bg-primary/15 text-primary flex items-center justify-center">
                      <KeyRound className="h-5 w-5" />
                    </div>
                  </CardContent>
                </Card>
                <Card>
                  <CardContent className="p-5 flex items-center justify-between">
                    <div>
                      <p className="text-xs font-medium text-muted-foreground">OTP Store</p>
                      <p className="text-2xl font-bold text-emerald-500 mt-1">Redis</p>
                    </div>
                    <div className="h-10 w-10 rounded-lg bg-emerald-500/15 text-emerald-500 flex items-center justify-center">
                      <Server className="h-5 w-5" />
                    </div>
                  </CardContent>
                </Card>
                <Card>
                  <CardContent className="p-5 flex items-center justify-between">
                    <div>
                      <p className="text-xs font-medium text-muted-foreground">Recent Logs</p>
                      <p className="text-2xl font-bold mt-1">{logs.length}</p>
                    </div>
                    <div className="h-10 w-10 rounded-lg bg-indigo-500/15 text-indigo-500 flex items-center justify-center">
                      <FileText className="h-5 w-5" />
                    </div>
                  </CardContent>
                </Card>
                <Card>
                  <CardContent className="p-5 flex items-center justify-between">
                    <div>
                      <p className="text-xs font-medium text-muted-foreground">Active Role</p>
                      <p className="text-lg font-bold mt-1">
                        {user.role === "super_admin" ? "Super Admin" : "Demo User"}
                      </p>
                    </div>
                    <div className="h-10 w-10 rounded-lg bg-amber-500/15 text-amber-500 flex items-center justify-center">
                      <Activity className="h-5 w-5" />
                    </div>
                  </CardContent>
                </Card>
              </div>

              <div className="grid gap-4 lg:grid-cols-3">
                <Card className="lg:col-span-2 flex flex-col justify-between">
                  <CardHeader>
                    <CardTitle>Active Configuration & Channels</CardTitle>
                    <CardDescription>
                      Live runtime policy: {stats?.otpTTLSeconds ?? 300}s TTL · {stats?.maxAttempts ?? 5} max attempts · {stats?.maxSendsPerHour ?? 3} sends/hr.
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-4">
                    <div className="flex flex-wrap gap-2">
                      <Badge variant="outline">SMS: {stats?.providers?.sms || "Mock / Sandbox"}</Badge>
                      <Badge variant="outline">Email: {stats?.providers?.email || "Mock / Sandbox"}</Badge>
                    </div>
                    <pre className="overflow-x-auto rounded-lg border bg-secondary/40 p-3 text-[11px] font-mono text-muted-foreground">
{`curl -X POST ${window.location.origin}/api/v1/otp/send \\
  -u "MyApp:my_secret_token" \\
  -H "Content-Type: application/json" \\
  -d '{"identifier":"+919876543210","channel":"sms","purpose":"login"}'`}
                    </pre>
                    <div className="flex flex-wrap gap-3">
                      <Button onClick={() => setNav("sandbox")}>
                        <FlaskConical className="h-4 w-4" /> Open OTP Test Sandbox
                      </Button>
                      <Button variant="outline" onClick={() => setNav("logs")}>
                        <FileText className="h-4 w-4" /> View Audit Logs
                      </Button>
                    </div>
                  </CardContent>
                </Card>

                <Card className="overflow-hidden bg-gradient-to-br from-[#1E1348] to-[#3B1F8E] text-white border-indigo-500/30">
                  <div className="relative h-48">
                    <ThreeSecurityOrb />
                    <div className="absolute bottom-3 left-4 right-4 flex items-center justify-between pointer-events-none">
                      <span className="text-xs font-semibold text-indigo-100">3D Crypto Core</span>
                      <span className="text-[10px] px-2 py-0.5 rounded-full bg-emerald-400/20 text-emerald-300 border border-emerald-400/30">
                        Active
                      </span>
                    </div>
                  </div>
                </Card>
              </div>
            </div>
          )}

          {/* OTP TEST SANDBOX */}
          {nav === "sandbox" && (
            <div className="grid gap-4 md:grid-cols-2">
              <Card>
                <CardHeader>
                  <CardTitle>1. Send Test OTP</CardTitle>
                  <CardDescription>
                    Generates a 6-digit OTP in Redis using CSPRNG + bcrypt(cost=10).
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  <form onSubmit={handleSandboxSend} className="space-y-3.5">
                    <div className="grid grid-cols-2 gap-3">
                      <div className="space-y-1.5">
                        <Label>Namespace</Label>
                        <Input value={sbNamespace} onChange={(e) => setSbNamespace(e.target.value)} />
                      </div>
                      <div className="space-y-1.5">
                        <Label>Purpose</Label>
                        <Input value={sbPurpose} onChange={(e) => setSbPurpose(e.target.value)} />
                      </div>
                    </div>

                    <div className="space-y-1.5">
                      <Label>Channel</Label>
                      <div className="grid grid-cols-2 gap-2">
                        <Button
                          type="button"
                          size="sm"
                          variant={sbChannel === "sms" ? "default" : "outline"}
                          onClick={() => {
                            setSbChannel("sms")
                            setSbIdentifier("+919876543210")
                          }}
                        >
                          <Smartphone className="h-3.5 w-3.5" /> SMS
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          variant={sbChannel === "email" ? "default" : "outline"}
                          onClick={() => {
                            setSbChannel("email")
                            setSbIdentifier("test@example.com")
                          }}
                        >
                          <Mail className="h-3.5 w-3.5" /> Email
                        </Button>
                      </div>
                    </div>

                    <div className="space-y-1.5">
                      <Label>{sbChannel === "sms" ? "Phone (E.164)" : "Email Address"}</Label>
                      <Input value={sbIdentifier} onChange={(e) => setSbIdentifier(e.target.value)} required />
                    </div>

                    <label className="flex items-center gap-2 text-xs text-muted-foreground cursor-pointer">
                      <input type="checkbox" checked={sbDeliver} onChange={(e) => setSbDeliver(e.target.checked)} />
                      Dispatch via live provider (unchecked = safe local mock preview)
                    </label>

                    <Button type="submit" className="w-full" disabled={sbBusy}>
                      {sbBusy ? "Generating..." : "Send Test OTP"}
                    </Button>
                  </form>

                  {sbSendResult && (
                    <div className="mt-4 rounded-lg border bg-secondary/40 p-3 space-y-2 text-xs">
                      <div className="flex items-center justify-between">
                        <span className="text-muted-foreground font-medium">Delivery Mode</span>
                        <Badge variant="outline">{sbSendResult.deliveryStatus}</Badge>
                      </div>
                      {sbSendResult.sandboxOtpPreview && (
                        <div className="flex items-center justify-between rounded-md bg-emerald-500/10 border border-emerald-500/30 px-3 py-2">
                          <span className="text-emerald-600 dark:text-emerald-300 font-medium">Sandbox OTP Preview</span>
                          <span className="font-mono text-base font-bold tracking-widest text-emerald-600 dark:text-emerald-400">
                            {sbSendResult.sandboxOtpPreview}
                          </span>
                        </div>
                      )}
                      <pre className="overflow-x-auto text-[11px] text-muted-foreground bg-card p-2 rounded border">
                        {JSON.stringify(sbSendResult, null, 2)}
                      </pre>
                    </div>
                  )}
                </CardContent>
              </Card>

              <Card>
                <CardHeader>
                  <CardTitle>2. Validate / Verify OTP</CardTitle>
                  <CardDescription>
                    Executes atomic Redis Lua attempt reservation and single-use consumption.
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  <form onSubmit={handleSandboxVerify} className="space-y-4">
                    <div className="space-y-1.5">
                      <Label>OTP Session ID (otpId)</Label>
                      <Input
                        className="font-mono text-xs"
                        placeholder="otp_..."
                        value={sbOtpID}
                        onChange={(e) => setSbOtpID(e.target.value)}
                        required
                      />
                    </div>
                    <div className="space-y-1.5">
                      <Label>6-Digit OTP Code</Label>
                      <Input
                        placeholder="000000"
                        className="font-mono tracking-widest text-lg"
                        value={sbOtpInput}
                        onChange={(e) => setSbOtpInput(e.target.value)}
                        required
                      />
                    </div>
                    <div className="flex gap-2">
                      <Button type="submit" className="flex-1" disabled={sbBusy}>Verify OTP</Button>
                      <Button type="button" variant="outline" disabled={sbBusy} onClick={() => setSbOtpInput("000000")}>
                        Test Wrong
                      </Button>
                      <Button
                        type="button"
                        variant="ghost"
                        onClick={() => {
                          setSbSendResult(null)
                          setSbVerifyResult(null)
                          setSbOtpID("")
                          setSbOtpInput("")
                        }}
                      >
                        Clear
                      </Button>
                    </div>
                  </form>

                  {sbVerifyResult && (
                    <div className="mt-4 rounded-lg border bg-secondary/40 p-3.5 space-y-2">
                      <div className="flex items-center gap-2">
                        {sbVerifyResult.valid ? (
                          <>
                            <CheckCircle2 className="h-4 w-4 text-emerald-500" />
                            <span className="text-sm font-semibold text-emerald-600 dark:text-emerald-400">
                              OTP Verified (Single-Use Consumed)
                            </span>
                          </>
                        ) : (
                          <>
                            <XCircle className="h-4 w-4 text-red-500" />
                            <span className="text-sm font-semibold text-red-500">
                              Verification Failed: {sbVerifyResult.error}
                            </span>
                          </>
                        )}
                      </div>
                      <pre className="overflow-x-auto text-[11px] text-muted-foreground bg-card p-2 rounded border">
                        {JSON.stringify(sbVerifyResult, null, 2)}
                      </pre>
                    </div>
                  )}
                </CardContent>
              </Card>
            </div>
          )}

          {/* AUDIT LOGS */}
          {nav === "logs" && (
            <Card>
              <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-3">
                <div>
                  <CardTitle>OTP Audit Logs</CardTitle>
                  <CardDescription>
                    PII-safe event stream (identifiers stored as truncated HMAC-SHA256 digests).
                  </CardDescription>
                </div>
                <div className="flex items-center gap-2">
                  <select
                    aria-label="Filter logs by status"
                    value={logStatusFilter}
                    onChange={(e) => {
                      setLogStatusFilter(e.target.value)
                      loadLogs(e.target.value)
                    }}
                    className="h-8 rounded-md border border-input bg-background px-2.5 text-xs"
                  >
                    <option value="">All Statuses</option>
                    <option value="sent">sent</option>
                    <option value="verified">verified</option>
                    <option value="failed">failed</option>
                  </select>
                  <Button variant="outline" size="sm" onClick={() => loadLogs()}>
                    <RefreshCw className="h-3.5 w-3.5" /> Refresh
                  </Button>
                </div>
              </CardHeader>
              <CardContent>
                {logs.length === 0 ? (
                  <p className="text-xs text-muted-foreground py-8 text-center">
                    No OTP events recorded yet. Send or verify a test OTP in the Sandbox to see live logs here.
                  </p>
                ) : (
                  <div className="overflow-x-auto">
                    <table className="w-full text-xs">
                      <thead>
                        <tr className="border-b text-left text-muted-foreground">
                          <th className="pb-2.5 font-medium">Time</th>
                          <th className="pb-2.5 font-medium">OTP ID</th>
                          <th className="pb-2.5 font-medium">Namespace</th>
                          <th className="pb-2.5 font-medium">Identifier Hash</th>
                          <th className="pb-2.5 font-medium">Provider</th>
                          <th className="pb-2.5 font-medium">Status</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y">
                        {logs.map((l, idx) => (
                          <tr key={`${l.otpId}-${idx}`}>
                            <td className="py-2.5 text-muted-foreground whitespace-nowrap">
                              {new Date(l.sentAt).toLocaleTimeString()}
                            </td>
                            <td className="py-2.5 font-mono">{l.otpId.slice(0, 14)}…</td>
                            <td className="py-2.5">{l.namespace}</td>
                            <td className="py-2.5 font-mono text-muted-foreground">{l.identifierHash}</td>
                            <td className="py-2.5">{l.provider || "-"}</td>
                            <td className="py-2.5">
                              <Badge variant={l.status === "verified" ? "success" : l.status === "failed" ? "destructive" : "outline"}>
                                {l.status}
                              </Badge>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </CardContent>
            </Card>
          )}

          {/* APPS & API KEYS */}
          {nav === "apps" && (
            <div className="space-y-4">
              {!hasPerm("apps:write") && (
                <div className="flex items-center gap-2.5 rounded-lg border border-amber-500/30 bg-amber-500/10 px-4 py-3 text-xs text-amber-700 dark:text-amber-300">
                  <Lock className="h-4 w-4 shrink-0" />
                  You are signed in as <strong>Demo User</strong> (read-only). Creating apps or rotating secrets requires Super Admin.
                </div>
              )}

              {hasPerm("apps:write") && (
                <Card>
                  <CardHeader>
                    <CardTitle>Register Client Application</CardTitle>
                    <CardDescription>Provision a 256-bit API secret for a backend service.</CardDescription>
                  </CardHeader>
                  <CardContent>
                    <form onSubmit={handleCreateApp} className="flex flex-wrap gap-3 items-end">
                      <div className="space-y-1.5 flex-1 min-w-[180px]">
                        <Label>Namespace</Label>
                        <Input placeholder="mobile-app" value={newNs} onChange={(e) => setNewNs(e.target.value)} required />
                      </div>
                      <div className="space-y-1.5 flex-1 min-w-[180px]">
                        <Label>Display Name</Label>
                        <Input placeholder="iOS / Android App" value={newName} onChange={(e) => setNewName(e.target.value)} />
                      </div>
                      <Button type="submit">
                        <Plus className="h-4 w-4" /> Create App
                      </Button>
                    </form>

                    {secretBanner && (
                      <div className="mt-4 flex items-center justify-between gap-3 rounded-md border border-emerald-500/40 bg-emerald-500/10 p-3 text-xs font-mono text-emerald-700 dark:text-emerald-300">
                        <span className="break-all">{secretBanner}</span>
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          aria-label="Copy secret"
                          onClick={() => navigator.clipboard.writeText(secretBanner.split(": ").pop() || "")}
                        >
                          <Copy className="h-3.5 w-3.5" />
                        </Button>
                      </div>
                    )}
                  </CardContent>
                </Card>
              )}

              <Card>
                <CardHeader className="flex flex-row items-center justify-between">
                  <div>
                    <CardTitle>Registered Applications</CardTitle>
                    <CardDescription>Secrets are stored solely as HMAC-SHA256 digests.</CardDescription>
                  </div>
                  <Button variant="outline" size="sm" onClick={loadAll}>
                    <RefreshCw className="h-3.5 w-3.5" /> Refresh
                  </Button>
                </CardHeader>
                <CardContent>
                  <div className="overflow-x-auto">
                    <table className="w-full text-sm">
                      <thead>
                        <tr className="border-b text-left text-xs text-muted-foreground">
                          <th className="pb-3 font-medium">Namespace</th>
                          <th className="pb-3 font-medium">Name</th>
                          <th className="pb-3 font-medium">Channels</th>
                          <th className="pb-3 font-medium">Status</th>
                          <th className="pb-3 font-medium text-right">Actions</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y">
                        {apps.map((a) => (
                          <tr key={a.namespace}>
                            <td className="py-3 font-mono text-xs">{a.namespace}</td>
                            <td className="py-3">{a.name || "-"}</td>
                            <td className="py-3">
                              <div className="flex gap-1">
                                {(a.allowed_channels || []).map((c) => (
                                  <Badge key={c} variant="outline">{c}</Badge>
                                ))}
                              </div>
                            </td>
                            <td className="py-3">
                              <Badge variant={a.is_active ? "success" : "destructive"}>
                                {a.is_active ? "Active" : "Disabled"}
                              </Badge>
                            </td>
                            <td className="py-3 text-right space-x-2">
                              <Button
                                size="sm"
                                variant="outline"
                                disabled={!hasPerm("apps:write")}
                                onClick={() => handleToggleApp(a.namespace, !a.is_active)}
                              >
                                {a.is_active ? "Disable" : "Enable"}
                              </Button>
                              <Button
                                size="sm"
                                variant="destructive"
                                disabled={!hasPerm("apps:rotate")}
                                onClick={() => handleRotate(a.namespace)}
                              >
                                Rotate Key
                              </Button>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </CardContent>
              </Card>
            </div>
          )}

          {/* ALERTS & HEALTH */}
          {nav === "alerts" && (
            <div className="space-y-4">
              <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
                <Card>
                  <CardContent className="p-4">
                    <p className="text-xs text-muted-foreground">Redis Store</p>
                    <p className="text-base font-bold text-emerald-500 mt-1">{alerts?.redis || "connected"}</p>
                  </CardContent>
                </Card>
                <Card>
                  <CardContent className="p-4">
                    <p className="text-xs text-muted-foreground">SMS Provider</p>
                    <p className="text-base font-bold mt-1">{alerts?.smsProvider || "mock_sandbox"}</p>
                  </CardContent>
                </Card>
                <Card>
                  <CardContent className="p-4">
                    <p className="text-xs text-muted-foreground">Email Provider</p>
                    <p className="text-base font-bold mt-1">{alerts?.emailProvider || "mock_sandbox"}</p>
                  </CardContent>
                </Card>
                <Card>
                  <CardContent className="p-4">
                    <p className="text-xs text-muted-foreground">Telegram Alerts</p>
                    <p className="text-base font-bold mt-1">
                      {alerts?.telegramConfigured ? "Configured" : "Not Set"}
                    </p>
                  </CardContent>
                </Card>
              </div>

              <Card>
                <CardHeader className="flex flex-row items-center justify-between gap-2">
                  <div>
                    <CardTitle>Prometheus Alert Rules</CardTitle>
                    <CardDescription>Configured in deploy/alerts.yml & Alertmanager.</CardDescription>
                  </div>
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={!hasPerm("apps:write")}
                    onClick={handleTestAlert}
                  >
                    <Bell className="h-3.5 w-3.5" /> Send Test Alert
                  </Button>
                </CardHeader>
                <CardContent className="space-y-3">
                  {alertTestMsg && (
                    <p className="text-xs bg-secondary/60 border rounded-md px-3 py-2">{alertTestMsg}</p>
                  )}
                  <table className="w-full text-xs">
                    <thead>
                      <tr className="border-b text-left text-muted-foreground">
                        <th className="pb-2.5 font-medium">Alert Rule</th>
                        <th className="pb-2.5 font-medium">Trigger Condition</th>
                        <th className="pb-2.5 font-medium">Severity</th>
                        <th className="pb-2.5 font-medium">State</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y">
                      {(alerts?.rules || []).map((rule) => (
                        <tr key={rule.name}>
                          <td className="py-2.5 font-mono font-medium">{rule.name}</td>
                          <td className="py-2.5 text-muted-foreground">{rule.condition}</td>
                          <td className="py-2.5">
                            <Badge variant={rule.severity === "critical" ? "destructive" : "outline"}>
                              {rule.severity}
                            </Badge>
                          </td>
                          <td className="py-2.5">
                            <Badge variant="success">{rule.state}</Badge>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </CardContent>
              </Card>
            </div>
          )}

          {/* PROFILE & ROLES */}
          {nav === "profile" && (
            <div className="grid gap-4 lg:grid-cols-2">
              <Card>
                <CardHeader>
                  <CardTitle>Profile & Security Posture</CardTitle>
                  <CardDescription>
                    Signed in as <span className="font-mono text-foreground">{user.email}</span>
                    {sessionExp ? ` · Session expires ${new Date(sessionExp * 1000).toLocaleTimeString()}` : ""}
                  </CardDescription>
                </CardHeader>
                <CardContent className="space-y-4">
                  <div className="flex flex-wrap gap-2">
                    {user.permissions.map((p) => (
                      <Badge key={p} variant="success">{p}</Badge>
                    ))}
                  </div>
                  <div className="rounded-lg border bg-secondary/40 p-3 flex flex-wrap gap-2 items-center text-xs">
                    <span className="font-semibold text-muted-foreground mr-1">Active Security Controls:</span>
                    <Badge variant="outline">HMAC-SHA256 API Auth</Badge>
                    <Badge variant="outline">bcrypt (cost=10) OTPs</Badge>
                    <Badge variant="outline">Atomic Redis Lua</Badge>
                    <Badge variant="outline">5-Attempt Lockout</Badge>
                    <Badge variant="outline">HttpOnly Strict Session</Badge>
                  </div>

                  {user.role === "super_admin" ? (
                    <form onSubmit={handleChangePassword} className="pt-2 border-t space-y-3">
                      <h4 className="text-xs font-semibold">Change Super Admin Password</h4>
                      <div className="space-y-1.5">
                        <Label>Current Password</Label>
                        <Input type="password" value={curPass} onChange={(e) => setCurPass(e.target.value)} required />
                      </div>
                      <div className="space-y-1.5">
                        <Label>New Password (min 12 chars)</Label>
                        <Input type="password" value={nextPass} onChange={(e) => setNextPass(e.target.value)} required />
                      </div>
                      {passMsg && <p className="text-xs text-primary">{passMsg}</p>}
                      <Button type="submit" size="sm">Update Password & Revoke Old Sessions</Button>
                    </form>
                  ) : (
                    <p className="text-xs text-muted-foreground pt-2 border-t">
                      Demo User password is fixed and cannot be changed.
                    </p>
                  )}
                </CardContent>
              </Card>

              <Card>
                <CardHeader>
                  <CardTitle>RBAC Matrix</CardTitle>
                  <CardDescription>Enforced server-side on every Admin API route.</CardDescription>
                </CardHeader>
                <CardContent>
                  <table className="w-full text-sm">
                    <thead>
                      <tr className="border-b text-left text-xs text-muted-foreground">
                        <th className="py-2.5 font-medium">Permission</th>
                        <th className="py-2.5 font-medium">Super Admin</th>
                        <th className="py-2.5 font-medium">Demo User</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y text-xs">
                      <tr><td className="py-2.5 font-mono">apps:read / logs / alerts</td><td>✅ Allowed</td><td>✅ Allowed</td></tr>
                      <tr><td className="py-2.5 font-mono">otp:test (Sandbox)</td><td>✅ Allowed</td><td>✅ Allowed</td></tr>
                      <tr><td className="py-2.5 font-mono">apps:write</td><td>✅ Allowed</td><td>❌ Forbidden (403)</td></tr>
                      <tr><td className="py-2.5 font-mono">apps:rotate</td><td>✅ Allowed</td><td>❌ Forbidden (403)</td></tr>
                      <tr><td className="py-2.5 font-mono">auth:password / forgot</td><td>✅ Allowed</td><td>❌ Blocked</td></tr>
                    </tbody>
                  </table>
                </CardContent>
              </Card>
            </div>
          )}
        </main>
      </div>
    </div>
  )
}
