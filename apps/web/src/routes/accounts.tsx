import { useEffect, useState } from "react";
import { createFileRoute } from "@tanstack/react-router";
import { Boxes, QrCode, RefreshCw } from "lucide-react";
import { AppShell } from "../components/layout/app-shell";
import { api, WhatsAppAccount } from "../lib/api";

export const Route = createFileRoute("/accounts")({ component: AccountsRoute });
function AccountsRoute() {
  const [items, setItems] = useState<WhatsAppAccount[]>([]);
  const [error, setError] = useState("");
  const [qr, setQr] = useState("");
  useEffect(() => { api.get<{ accounts: WhatsAppAccount[] }>("/accounts").then((r) => setItems(r.accounts)).catch((e) => setError(e.message)); }, []);
  async function connect(id: number) {
    setError(""); setQr("");
    try {
      await api.post(`/accounts/${id}/connect`);
      const result = await api.get<{ qrCode?: string }>(`/accounts/${id}/qr`);
      setQr(result.qrCode ?? "");
      const updated = await api.get<{ accounts: WhatsAppAccount[] }>("/accounts");
      setItems(updated.accounts);
    } catch (e) { setError(e instanceof Error ? e.message : "Could not connect account"); }
  }
  return <AppShell><div className="content-page"><header className="page-topbar"><div><p className="eyebrow">CHANNELS</p><h1>WhatsApp accounts</h1><p className="muted">Manage connected WhatsApp sessions.</p></div><button className="button button-secondary"><Boxes size={16} /> Add account</button></header>{error && <div className="inline-error">{error}</div>}<div className="account-grid">{items.map((account) => <article className="account-card" key={account.id}><div className="account-card-top"><div className="account-icon"><Boxes size={20} /></div><span className={account.status === "connected" ? "pill-success" : "pill-muted"}>{account.status}</span></div><h3>{account.name}</h3><p>{account.phone_number || "Phone number not available"}</p><div className="account-card-bottom"><span>OpenWA · #{account.id}</span><button className="button button-secondary button-small" onClick={() => void connect(account.id)}><QrCode size={15} /> Connect / QR</button></div></article>)}</div>{items.length === 0 && <div className="data-card table-empty">No WhatsApp accounts configured.</div>}{qr && <div className="qr-modal"><div className="qr-card"><button className="modal-close" onClick={() => setQr("")}>×</button><h2>Scan with WhatsApp</h2><p>Open WhatsApp → Linked devices → Link a device.</p><img src={qr} alt="WhatsApp connection QR code" /><button className="button button-secondary" onClick={() => setQr("")}><RefreshCw size={15} /> Close</button></div></div>}</div></AppShell>;
}
