import { useCallback, useEffect, useState } from "react";
import { createFileRoute } from "@tanstack/react-router";
import { Activity, ArrowDownLeft, ArrowUpRight, MessageCircle, RefreshCw, Search } from "lucide-react";
import { AppShell } from "../components/layout/app-shell";
import { api, WhatsAppAccount } from "../lib/api";
import { formatMessageTime, initials } from "../lib/utils";

export const Route = createFileRoute("/wall")({ component: WallRoute });

type WallMessage = {
  id: number; account_id: number; account_name: string; chat_id: string; chat_title: string;
  group_id?: number | null; sender_jid?: string; sender_name?: string;
  direction: "inbound" | "outbound"; type: string; body: string; status: string; sent_at: string;
};

function senderLabel(message: WallMessage) {
  if (message.direction === "outbound") return "MJB Connect";
  const name = message.sender_name?.trim();
  if (name && !name.includes("@")) return name;
  const jid = message.sender_jid || name || "";
  const number = jid.replace(/@(c\.us|s\.whatsapp\.net)$/, "");
  return /^\d{8,15}$/.test(number) ? "+" + number : number || "Unknown sender";
}

function WallRoute() {
  const [items, setItems] = useState<WallMessage[]>([]);
  const [accounts, setAccounts] = useState<WhatsAppAccount[]>([]);
  const [accountID, setAccountID] = useState("");
  const [direction, setDirection] = useState("");
  const [search, setSearch] = useState("");
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState("");
  const [nextBefore, setNextBefore] = useState<{ sentAt: string; id: number } | null>(null);
  const [hasMore, setHasMore] = useState(true);

  const query = useCallback(() => {
    const params = new URLSearchParams({ limit: "50" });
    if (accountID) params.set("account_id", accountID);
    if (direction) params.set("direction", direction);
    if (search.trim()) params.set("search", search.trim());
    return params.toString();
  }, [accountID, direction, search]);

  const load = useCallback(async (append = false) => {
    if (append) setLoadingMore(true); else setLoading(true);
    setError("");
    try {
      const params = new URLSearchParams(query());
      if (append && nextBefore) { params.set("before_sent_at", nextBefore.sentAt); params.set("before_id", String(nextBefore.id)); }
      const result = await api.get<{ messages: WallMessage[]; next_before_sent_at?: string | null; next_before_id?: number }>(`/messages/wall?${params.toString()}`);
      setItems((current) => append ? [...current, ...result.messages] : result.messages);
      setNextBefore(result.next_before_sent_at && result.next_before_id ? { sentAt: result.next_before_sent_at, id: result.next_before_id } : null);
      setHasMore(result.messages.length === 50 && !!result.next_before_sent_at && !!result.next_before_id);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load messages");
    } finally {
      setLoading(false);
      setLoadingMore(false);
    }
  }, [query, nextBefore]);

  useEffect(() => {
    void api.get<{ accounts: WhatsAppAccount[] }>("/accounts").then((r) => setAccounts(r.accounts)).catch(() => undefined);
  }, []);

  useEffect(() => {
    setNextBefore(null);
    setHasMore(true);
    const timer = window.setTimeout(() => { void load(false); }, 250);
    return () => window.clearTimeout(timer);
  }, [accountID, direction, search]);

  useEffect(() => {
    const timer = window.setInterval(() => { void load(false); }, 15000);
    return () => window.clearInterval(timer);
  }, [load]);

  return <AppShell>
    <div className="content-page wall-page">
      <header className="page-topbar">
        <div><p className="eyebrow">MESSAGING</p><h1>Message Wall</h1><p className="muted">Every WhatsApp message across your connected accounts, newest first.</p></div>
        <button className="button button-secondary" onClick={() => void load(false)}><RefreshCw size={15} /> Refresh</button>
      </header>
      <div className="wall-toolbar">
        <div className="wall-search"><Search size={16} /><input value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Search message, sender or phone" /></div>
        <select value={accountID} onChange={(e) => setAccountID(e.target.value)}><option value="">All accounts</option>{accounts.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}</select>
        <select value={direction} onChange={(e) => setDirection(e.target.value)}><option value="">All messages</option><option value="inbound">Incoming</option><option value="outbound">Outgoing</option></select>
        <span className="wall-live"><i /> Live · 15 sec</span>
      </div>
      {error && <div className="inline-error">{error}<button onClick={() => void load(false)}>Retry</button></div>}
      <section className="wall-feed">
        {loading && items.length === 0 ? <div className="wall-empty">Loading messages…</div> : items.length === 0 ? <div className="wall-empty"><Activity size={26} /><strong>No messages found</strong><span>Messages from connected WhatsApp accounts will appear here.</span></div> : items.map((message) => (
          <article className="wall-item" key={message.id}>
            <div className={message.direction === "inbound" ? "wall-direction inbound" : "wall-direction outbound"}>{message.direction === "inbound" ? <ArrowDownLeft size={16} /> : <ArrowUpRight size={16} />}</div>
            <div className="wall-avatar">{initials(message.chat_title || message.sender_name || "M")}</div>
            <div className="wall-message-content">
              <div className="wall-message-top"><strong>{message.chat_title || message.chat_id}</strong><time>{formatMessageTime(message.sent_at)}</time></div>
              <div className="wall-message-sub">{senderLabel(message)} <span>·</span> {message.account_name} <span>·</span> {message.direction === "inbound" ? "Incoming" : "Outgoing"}</div>
              <p>{message.body || (message.type !== "text" ? `[${message.type} message]` : "Message")}</p>
              <a href={`/inbox?chat_id=${encodeURIComponent(message.chat_id)}`}>Open conversation <MessageCircle size={13} /></a>
            </div>
          </article>
        ))}
      </section>
      {hasMore && items.length > 0 && <div className="wall-load-more"><button className="button button-secondary" disabled={loadingMore} onClick={() => void load(true)}>{loadingMore ? "Loading…" : "Load older messages"}</button></div>}
    </div>
  </AppShell>;
}
