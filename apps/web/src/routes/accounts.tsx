import { useCallback, useEffect, useState, type FormEvent } from "react";
import { createFileRoute } from "@tanstack/react-router";
import {
  Boxes, CheckCircle2, CircleAlert, LoaderCircle, Plus, QrCode,
  RefreshCw, Smartphone, Unplug, Wifi, X,
} from "lucide-react";
import { AppShell } from "../components/layout/app-shell";
import { api, WhatsAppAccount } from "../lib/api";

export const Route = createFileRoute("/accounts")({ component: AccountsRoute });

type QRResponse = Record<string, unknown> | string;

function findQR(value: unknown, depth = 0): string {
  if (depth > 4 || value == null) return "";
  if (typeof value === "string") {
    const trimmed = value.trim();
    return (trimmed.startsWith("data:image/") || /^[A-Za-z0-9+/=\\r\\n]{100,}$/.test(trimmed) || trimmed.startsWith("https://") || trimmed.startsWith("http://"))
      ? (trimmed.startsWith("data:") || trimmed.startsWith("http") ? trimmed : `data:image/png;base64,${trimmed.replace(/\s/g, "")}`)
      : "";
  }
  if (Array.isArray(value)) {
    for (const item of value) { const result = findQR(item, depth + 1); if (result) return result; }
    return "";
  }
  if (typeof value === "object") {
    const record = value as Record<string, unknown>;
    for (const key of ["qrCode", "qr_code", "qr", "dataUrl", "data_url", "base64", "image", "value"]) {
      if (key in record) { const result = findQR(record[key], depth + 1); if (result) return result; }
    }
    for (const key of ["data", "result", "session"]) {
      if (key in record) { const result = findQR(record[key], depth + 1); if (result) return result; }
    }
  }
  return "";
}

function connectionStatus(value: unknown): string {
  if (typeof value === "string") return value.toLowerCase();
  if (value && typeof value === "object") {
    const record = value as Record<string, unknown>;
    for (const key of ["status", "state"]) {
      if (typeof record[key] === "string") return (record[key] as string).toLowerCase();
    }
    for (const key of ["session", "data", "result"]) {
      const nested = connectionStatus(record[key]);
      if (nested) return nested;
    }
  }
  return "";
}

function AccountsRoute() {
  const [items, setItems] = useState<WhatsAppAccount[]>([]);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [qr, setQr] = useState("");
  const [qrAccount, setQrAccount] = useState("");
  const [qrAccountId, setQrAccountId] = useState<number | null>(null);
  const [loading, setLoading] = useState(true);
  const [busyId, setBusyId] = useState<number | null>(null);
  const [showCreate, setShowCreate] = useState(false);
  const [accountName, setAccountName] = useState("");
  const [saving, setSaving] = useState(false);

  const loadAccounts = useCallback(async () => {
    const result = await api.get<{ accounts: WhatsAppAccount[] }>("/accounts");
    setItems(result.accounts);
  }, []);

  useEffect(() => {
    let active = true;
    api.get<{ accounts: WhatsAppAccount[] }>("/accounts")
      .then((result) => { if (active) setItems(result.accounts); })
      .catch((e) => { if (active) setError(e instanceof Error ? e.message : "Could not load accounts"); })
      .finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, []);

  async function createAccount(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const name = accountName.trim();
    if (!name) return;
    setSaving(true); setError(""); setNotice("");
    try {
      await api.post("/accounts", { name });
      setAccountName("");
      setShowCreate(false);
      await loadAccounts();
      setNotice("WhatsApp account created. Select Connect to link its device.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not create WhatsApp account");
    } finally { setSaving(false); }
  }

  useEffect(() => {
    if (qrAccountId === null) return;
    let active = true;
    let timer: number | undefined;
    const checkConnection = async () => {
      const statusResult = await api.get<unknown>(`/accounts/${qrAccountId}/connection`).catch(() => null);
      const status = connectionStatus(statusResult);
      if (["ready", "connected", "authenticated"].includes(status)) {
        if (!active) return;
        setQr("");
        setQrAccountId(null);
        setNotice(`${qrAccount} is connected to WhatsApp.`);
        await loadAccounts().catch(() => undefined);
        return;
      }
      if (["failed", "error", "action_required"].includes(status)) {
        if (!active) return;
        setQrAccountId(null);
        setQr("");
        setError(`WhatsApp session needs attention (${status}). Please try connecting again.`);
        await loadAccounts().catch(() => undefined);
        return;
      }
      try {
        const qrResult = await api.get<QRResponse>(`/accounts/${qrAccountId}/qr`);
        const image = findQR(qrResult);
        if (active && image) setQr(image);
      } catch {
        // OpenWA returns an error until the QR is ready; retry on the next poll.
      }
      await loadAccounts().catch(() => undefined);
      if (active) timer = window.setTimeout(() => void checkConnection(), 2500);
    };
    void checkConnection();
    return () => { active = false; if (timer !== undefined) window.clearTimeout(timer); };
  }, [qrAccountId, qrAccount, loadAccounts]);

  async function connect(account: WhatsAppAccount) {
    setBusyId(account.id); setError(""); setNotice(""); setQr(""); setQrAccount(account.name);
    try {
      await api.post(`/accounts/${account.id}/connect`);
      setQrAccountId(account.id);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not start WhatsApp connection");
    } finally {
      setBusyId(null);
      await loadAccounts().catch(() => undefined);
    }
  }

  async function disconnect(account: WhatsAppAccount) {
    if (!window.confirm(`Unlink the WhatsApp device for “${account.name}”? This logs the device out of WhatsApp. The next connection will require scanning a fresh QR code.`)) return;
    setBusyId(account.id); setError(""); setNotice("");
    try {
      await api.post(`/accounts/${account.id}/disconnect`);
      await loadAccounts();
      setNotice(`${account.name}: WhatsApp device unlinked. Connect again to scan a fresh QR code.`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not disconnect account");
    } finally { setBusyId(null); }
  }

  async function refresh() {
    setError("");
    try { await loadAccounts(); setNotice("Account status refreshed."); }
    catch (e) { setError(e instanceof Error ? e.message : "Could not refresh accounts"); }
  }

  return (
    <AppShell>
      <div className="content-page">
        <header className="page-topbar">
          <div>
            <p className="eyebrow">CHANNELS</p>
            <h1>WhatsApp accounts</h1>
            <p className="muted">Connect WhatsApp devices to manage messages and groups from this workspace.</p>
          </div>
          <div className="account-page-actions">
            <button className="button button-secondary" onClick={() => void refresh()} disabled={loading || busyId !== null}><RefreshCw size={15} /> Refresh</button>
            <button className="button button-primary" onClick={() => { setAccountName(""); setShowCreate(true); }}><Plus size={16} /> Add account</button>
          </div>
        </header>

        {error && <div className="inline-error"><CircleAlert size={15} /> {error}<button onClick={() => setError("")}>Dismiss</button></div>}
        {notice && <div className="account-notice"><CheckCircle2 size={15} /> {notice}<button onClick={() => setNotice("")}>Dismiss</button></div>}

        <section className="account-help">
          <div className="account-help-icon"><Smartphone size={20} /></div>
          <div><strong>How to link a WhatsApp device</strong><p>Add an account, choose Connect, then scan the QR code using WhatsApp on your phone: <b>Settings → Linked devices → Link a device</b>.</p></div>
        </section>

        <div className="account-section-heading"><div><h2>Your connected channels</h2><p>{items.length} {items.length === 1 ? "account" : "accounts"} configured</p></div></div>

        {loading ? (
          <div className="data-card table-empty"><LoaderCircle className="spin" size={18} /> Loading WhatsApp accounts…</div>
        ) : items.length === 0 ? (
          <div className="data-card account-empty">
            <div className="account-empty-icon"><Boxes size={24} /></div>
            <h3>No WhatsApp accounts yet</h3>
            <p>Create your first account to connect a WhatsApp device and start syncing groups.</p>
            <button className="button button-primary" onClick={() => setShowCreate(true)}><Plus size={15} /> Add your first account</button>
          </div>
        ) : (
          <div className="account-grid">
            {items.map((account) => {
              const connected = account.status === "connected";
              const busy = busyId === account.id;
              return (
                <article className="account-card" key={account.id}>
                  <div className="account-card-top">
                    <div className="account-icon"><Boxes size={20} /></div>
                    <span className={connected ? "pill-success" : "pill-muted"}>{connected && <i className="account-status-dot" />}{account.status}</span>
                  </div>
                  <h3>{account.name}</h3>
                  <p>{account.phone_number || "Phone number not available"}</p>
                  <div className="account-card-meta">
                    <span>{account.provider.toUpperCase()} · #{account.id}</span>
                    {account.last_connected_at && <span>Last connected {new Date(account.last_connected_at).toLocaleString()}</span>}
                  </div>
                  <div className="account-card-bottom">
                    {connected ? (
                      <button className="button button-secondary button-small" onClick={() => void disconnect(account)} disabled={busy}><Unplug size={14} /> Disconnect</button>
                    ) : (
                      <button className="button button-primary button-small" onClick={() => void connect(account)} disabled={busy}>
                        {busy ? <LoaderCircle className="spin" size={14} /> : <QrCode size={14} />}
                        {busy ? "Preparing…" : "Connect device"}
                      </button>
                    )}
                    <span className={connected ? "account-connection-label online" : "account-connection-label"}>{connected ? <><Wifi size={13} /> Online</> : "Not linked"}</span>
                  </div>
                </article>
              );
            })}
          </div>
        )}
      </div>

      {showCreate && (
        <div className="contact-modal" onMouseDown={(event) => { if (event.target === event.currentTarget) setShowCreate(false); }}>
          <section className="contact-dialog" role="dialog" aria-modal="true" aria-labelledby="account-create-title">
            <header className="contact-dialog-header">
              <div><h2 id="account-create-title">Add WhatsApp account</h2><p>Create a channel before linking its WhatsApp device.</p></div>
              <button className="icon-button" onClick={() => setShowCreate(false)} aria-label="Close"><X size={18} /></button>
            </header>
            <form className="contact-form" onSubmit={createAccount}>
              <label>Account name <span>*</span><input autoFocus maxLength={150} required value={accountName} onChange={(event) => setAccountName(event.target.value)} placeholder="e.g. MJB Sales WhatsApp" /><small>Use a name that helps your team identify this WhatsApp number.</small></label>
              <div className="contact-dialog-actions">
                <button type="button" className="button button-secondary" onClick={() => setShowCreate(false)} disabled={saving}>Cancel</button>
                <button type="submit" className="button button-primary" disabled={saving || !accountName.trim()}>{saving ? <LoaderCircle className="spin" size={14} /> : <Plus size={15} />}{saving ? "Creating…" : "Create account"}</button>
              </div>
            </form>
          </section>
        </div>
      )}

      {qrAccountId !== null && (
        <div className="qr-modal" onMouseDown={(event) => { if (event.target === event.currentTarget) setQr(""); }}>
          <div className="qr-card">
            <button className="modal-close" onClick={() => setQr("")} aria-label="Close QR code"><X size={19} /></button>
            <div className="qr-heading-icon"><QrCode size={21} /></div>
            <h2>Link {qrAccount}</h2>
            <p>Open WhatsApp on your phone, go to <b>Linked devices → Link a device</b>, then scan this QR code.</p>
            {qr ? <img src={qr} alt="WhatsApp device-linking QR code" /> : <div className="qr-loading"><LoaderCircle className="spin" size={22} /><span>Preparing your QR code…</span></div>}
            <div className="qr-security-note">Keep this QR code private. It gives access to this WhatsApp account. The QR refreshes automatically.</div>
            <button className="button button-secondary" onClick={() => { setQr(""); setQrAccountId(null); }}>Close</button>
          </div>
        </div>
      )}
    </AppShell>
  );
}
