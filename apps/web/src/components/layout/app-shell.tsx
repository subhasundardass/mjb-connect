import { ReactNode, useEffect, useState } from "react";
import { Link, useNavigate, useRouterState } from "@tanstack/react-router";
import { Activity, BookUser, Boxes, ChevronDown, Download, LogOut, MessageCircle, Settings2, Users, PanelLeftClose } from "lucide-react";
import { api, ApiError, User } from "../../lib/api";
import { initials } from "../../lib/utils";

type InstallPromptEvent = Event & { prompt: () => Promise<void>; userChoice: Promise<{ outcome: "accepted" | "dismissed"; platform?: string }> };

const navigation = [
  { to: "/inbox", label: "Inbox", icon: MessageCircle },
  { to: "/wall", label: "Message Wall", icon: Activity },
  { to: "/contacts", label: "Contacts", icon: BookUser },
  { to: "/groups", label: "Groups", icon: Users },
  { to: "/accounts", label: "WhatsApp accounts", icon: Boxes },
  { to: "/settings", label: "Settings", icon: Settings2 },
] as const;

export function AppShell({ children }: { children: ReactNode }) {
  const navigate = useNavigate();
  const pathname = useRouterState({ select: (s) => s.location.pathname });
  const [user, setUser] = useState<User | null>(null);
  const [loading, setLoading] = useState(true);
  const [collapsed, setCollapsed] = useState(false);
  const [installPrompt, setInstallPrompt] = useState<InstallPromptEvent | null>(null);

  useEffect(() => {
    const onInstallPrompt = (event: Event) => {
      event.preventDefault();
      setInstallPrompt(event as InstallPromptEvent);
    };
    const onInstalled = () => setInstallPrompt(null);
    window.addEventListener("beforeinstallprompt", onInstallPrompt);
    window.addEventListener("appinstalled", onInstalled);
    return () => {
      window.removeEventListener("beforeinstallprompt", onInstallPrompt);
      window.removeEventListener("appinstalled", onInstalled);
    };
  }, []);

  async function installApp() {
    if (!installPrompt) return;
    try {
      await installPrompt.prompt();
      await installPrompt.userChoice;
    } catch {
      // The browser may reject an install prompt if its eligibility changes.
    } finally {
      setInstallPrompt(null);
    }
  }

  useEffect(() => {
    if ("serviceWorker" in navigator && import.meta.env.PROD) {
      void navigator.serviceWorker.register("/sw.js").catch(() => undefined);
    }
  }, []);

  useEffect(() => {
    let active = true;
    api.get<{ user: User }>("/auth/me")
      .then((result) => { if (active) setUser(result.user); })
      .catch((error) => {
        if (active && error instanceof ApiError && error.status === 401) void navigate({ to: "/login" });
        else if (active) void navigate({ to: "/login" });
      })
      .finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, [navigate]);

  async function logout() {
    try { await api.post("/auth/logout"); } finally { await navigate({ to: "/login" }); }
  }

  if (loading || !user) return <div className="app-loading"><div className="loading-mark"><MessageCircle /></div><span>Loading workspace…</span></div>;

  return (
    <div className={collapsed ? "app-layout sidebar-collapsed" : "app-layout"}>
      <aside className="sidebar">
        <div className="sidebar-brand">
          <div className="brand-mark"><MessageCircle size={21} /></div>
          {!collapsed && <div className="brand-copy"><strong>MJB Connect</strong><span>GROUP WORKSPACE</span></div>}
          <button className="icon-button sidebar-toggle" onClick={() => setCollapsed(!collapsed)} title="Toggle sidebar"><PanelLeftClose size={17} /></button>
        </div>
        <div className="workspace-switch"><div className="workspace-avatar">M</div>{!collapsed && <><div><strong>MJB Group</strong><span>Business workspace</span></div><ChevronDown size={15} /></>}</div>
        <div className="nav-caption">{!collapsed && "WORKSPACE"}</div>
        <nav className="main-nav">
          {navigation.map(({ to, label, icon: Icon }) => (
            <Link key={to} to={to} className={pathname.startsWith(to) ? "nav-link active" : "nav-link"} title={collapsed ? label : undefined}>
              <Icon size={18} /><span>{!collapsed && label}</span>
              {!collapsed && to === "/inbox" && <span className="nav-live-dot" />}
            </Link>
          ))}
        </nav>
        <div className="sidebar-bottom">
          <div className="system-status"><Activity size={15} /><span>{!collapsed && "Services connected"}</span><i /></div>
          <button className="user-menu" onClick={logout} title="Sign out">
            <div className="user-avatar">{initials(user.name)}</div>
            {!collapsed && <><div className="user-copy"><strong>{user.name}</strong><span>{user.email}</span></div><LogOut size={16} /></>}
          </button>
        </div>
      </aside>
      <main className="main-content">
        <div className="mobile-app-header">
          <div className="mobile-brand"><span className="brand-mark"><MessageCircle size={18} /></span><strong>MJB Connect</strong></div>
          <div className="mobile-header-actions">{installPrompt && <button className="mobile-install-button" onClick={() => void installApp()}><Download size={14} /> Install</button>}<button className="mobile-user" onClick={() => void logout()} title={`Sign out ${user.name}`} aria-label="Sign out">{initials(user.name)}</button></div>
        </div>
        {children}
      </main>
      <nav className="mobile-bottom-nav" aria-label="Main navigation">
        {navigation.map(({ to, label, icon: Icon }) => (
          <Link key={to} to={to} aria-label={label} className={pathname.startsWith(to) ? "mobile-nav-link active" : "mobile-nav-link"}>
            <Icon size={19} /><span>{label === "WhatsApp accounts" ? "Accounts" : label === "Message Wall" ? "Wall" : label}</span>
          </Link>
        ))}
      </nav>
    </div>
  );
}
