import { FormEvent, useCallback, useEffect, useMemo, useState } from "react";
import { createFileRoute } from "@tanstack/react-router";
import { Archive, ArrowLeft, ArrowDown, CheckCheck, CircleUserRound, Filter, MessageCircle, MoreHorizontal, Paperclip, Phone, Plus, Search, Send, Smile, Users } from "lucide-react";
import { AppShell } from "../components/layout/app-shell";
import { api, Conversation, Message, User } from "../lib/api";
import { formatMessageTime, formatTime, initials } from "../lib/utils";

export const Route = createFileRoute("/inbox")({ component: InboxRoute });

function contactLabel(chatID: string, groupID?: number | null) {
  if (groupID || chatID.endsWith("@g.us")) return chatID;
  const number = chatID.replace(/@(c\.us|s\.whatsapp\.net)$/, "");
  return /^\d{8,15}$/.test(number) ? "+" + number : number || chatID;
}

function messageSenderLabel(message: Message) {
  const name = message.sender_name?.trim();
  if (name) return name;
  const jid = message.sender_jid?.trim() || "";
  const number = jid.replace(/@(c\.us|s\.whatsapp\.net)$/, "");
  return /^\d{8,15}$/.test(number) ? "+" + number : number;
}

function InboxRoute() {
  return <AppShell><InboxPage /></AppShell>;
}

function InboxPage() {
  const [conversations, setConversations] = useState<Conversation[]>([]);
  const [selected, setSelected] = useState<Conversation | null>(null);
  const [messages, setMessages] = useState<Message[]>([]);
  const [filter, setFilter] = useState("open");
  const [search, setSearch] = useState("");
  const [draft, setDraft] = useState("");
  const [loading, setLoading] = useState(true);
  const [sending, setSending] = useState(false);
  const [error, setError] = useState("");
  const [users, setUsers] = useState<User[]>([]);

  const loadConversations = useCallback(async () => {
    try {
      const result = await api.get<{ conversations: Conversation[] }>(`/conversations?status=${filter}&limit=60&search=${encodeURIComponent(search)}`);
      setConversations(result.conversations);
      const requestedChat = new URLSearchParams(window.location.search).get("chat_id");
      setSelected((current) => current ? result.conversations.find((item) => item.id === current.id) ?? current : (requestedChat ? result.conversations.find((item) => item.chat_id === requestedChat) : undefined) ?? (window.matchMedia("(max-width: 760px)").matches ? null : result.conversations[0] ?? null));
    } catch (e) { setError(e instanceof Error ? e.message : "Could not load inbox"); }
    finally { setLoading(false); }
  }, [filter, search]);

  useEffect(() => { void loadConversations(); const timer = window.setInterval(loadConversations, 12000); return () => window.clearInterval(timer); }, [loadConversations]);
  useEffect(() => {
    api.get<{ users: User[] }>("/auth/users").then((r) => setUsers(r.users)).catch(() => undefined);
  }, []);
  useEffect(() => {
    if (!selected) { setMessages([]); return; }
    let active = true;
    const load = () => api.get<{ messages: Message[] }>(`/messages?chat_id=${encodeURIComponent(selected.chat_id)}&limit=80`)
      .then((r) => { if (active) setMessages([...r.messages].reverse()); })
      .catch((e) => { if (active) setError(e instanceof Error ? e.message : "Could not load messages"); });
    void load();
    void api.post(`/conversations/${selected.id}/read`).then(() => setConversations((items) => items.map((item) => item.id === selected.id ? { ...item, unread_count: 0 } : item))).catch(() => undefined);
    const timer = window.setInterval(load, 7000);
    return () => { active = false; window.clearInterval(timer); };
  }, [selected?.id, selected?.chat_id]);

  const visible = useMemo(() => conversations, [conversations]);

  async function sendMessage(event: FormEvent) {
    event.preventDefault();
    if (!selected || !draft.trim() || sending) return;
    setSending(true); setError("");
    const text = draft.trim();
    try {
      await api.post("/messages", { account_id: selected.account_id, chat_id: selected.chat_id, text }, { "Idempotency-Key": crypto.randomUUID() });
      setDraft("");
      const result = await api.get<{ messages: Message[] }>(`/messages?chat_id=${encodeURIComponent(selected.chat_id)}&limit=80`);
      setMessages([...result.messages].reverse());
      void loadConversations();
    } catch (e) { setError(e instanceof Error ? e.message : "Message could not be sent"); }
    finally { setSending(false); }
  }

  async function assign(userID: string) {
    if (!selected) return;
    const assigned = userID ? Number(userID) : null;
    try {
      await api.patch(`/conversations/${selected.id}/assignment`, { assigned_user_id: assigned, department_id: selected.department_id ?? null });
      setSelected({ ...selected, assigned_user_id: assigned, assigned_user_name: users.find((u) => u.id === assigned)?.name ?? "" });
      void loadConversations();
    } catch (e) { setError(e instanceof Error ? e.message : "Assignment failed"); }
  }

  async function archive() {
    if (!selected) return;
    try {
      await api.patch(`/conversations/${selected.id}/archive`, { archived: selected.status === "open" });
      setSelected(null); void loadConversations();
    } catch (e) { setError(e instanceof Error ? e.message : "Could not update conversation"); }
  }

  return (
    <div className="inbox-page">
      <header className="page-topbar"><div><p className="eyebrow">MESSAGING</p><h1>Inbox</h1><p className="muted">Manage customer and group conversations in one place.</p></div><button className="button button-secondary"><Plus size={16} /> New conversation</button></header>
      {error && <div className="inline-error">{error}<button onClick={() => setError("")}>Dismiss</button></div>}
      <section className={selected ? "inbox-workspace has-selection" : "inbox-workspace no-selection"}>
        <aside className="conversation-panel">
          <div className="conversation-heading"><div><strong>Conversations</strong><span>{conversations.length} loaded</span></div><button className="icon-button" title="Filters"><Filter size={17} /></button></div>
          <div className="search-box"><Search size={16} /><input value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Search conversations" /></div>
          <div className="filter-tabs"><button className={filter === "open" ? "selected" : ""} onClick={() => setFilter("open")}>Open</button><button className={filter === "archived" ? "selected" : ""} onClick={() => setFilter("archived")}>Archived</button><button className={filter === "all" ? "selected" : ""} onClick={() => setFilter("all")}>All</button></div>
          <div className="conversation-list">
            {loading ? <div className="empty-state">Loading conversations…</div> : visible.length === 0 ? <div className="empty-state"><MessageCircle size={24} /><strong>No conversations yet</strong><span>New WhatsApp messages will appear here.</span></div> : visible.map((item) => (
              <button key={item.id} className={selected?.id === item.id ? "conversation-item active" : "conversation-item"} onClick={() => setSelected(item)}>
                <div className="contact-avatar">{initials(item.title)}</div><div className="conversation-info"><div className="conversation-line"><strong>{item.title}</strong><time>{formatTime(item.last_message_at)}</time></div><p>{item.last_message_direction === "outbound" ? "You: " : ""}{item.last_message_body || "No message preview"}</p><div className="conversation-meta"><span>{item.account_name}</span>{item.assigned_user_name && <span>· {item.assigned_user_name}</span>}</div></div>
                {item.unread_count > 0 && <span className="unread-count">{item.unread_count}</span>}
              </button>
            ))}
          </div>
        </aside>
        <section className="chat-panel">
          {selected ? <>
            <header className="chat-header"><button className="mobile-chat-back" onClick={() => { setSelected(null); window.history.replaceState(window.history.state, "", "/inbox"); }} aria-label="Back to conversations"><ArrowLeft size={19} /></button><div className="contact-avatar large">{initials(selected.title)}</div><div className="chat-contact"><strong>{selected.title}</strong><span>{selected.group_id ? selected.chat_id : contactLabel(selected.chat_id)} · {selected.account_name}</span></div><div className="chat-actions"><button className="icon-button" title="Call"><Phone size={17} /></button><button className="icon-button" title="More"><MoreHorizontal size={19} /></button></div></header>
            <div className="chat-context"><span><span className="status-dot" /> {selected.status === "open" ? "Open conversation" : "Archived"}</span><span>{selected.assigned_user_name ? `Assigned to ${selected.assigned_user_name}` : "Unassigned"}</span></div>
            <div className="message-list">
              <div className="date-divider"><span>Conversation history</span></div>
              {messages.length === 0 ? <div className="empty-state">No messages in this conversation.</div> : messages.map((message) => (
                <div key={message.id} className={message.direction === "outbound" ? "message-row outgoing" : "message-row"}>
                  <div className="message-bubble">{message.direction === "inbound" && messageSenderLabel(message) && <div className="message-sender">{messageSenderLabel(message)}</div>}<p>{message.body || (message.type !== "text" ? `[${message.type} message]` : "")}</p><div className="message-meta"><time>{formatMessageTime(message.sent_at)}</time>{message.direction === "outbound" && <CheckCheck size={13} />}</div></div>
                </div>
              ))}
            </div>
            <form className="composer" onSubmit={sendMessage}><div className="composer-tools"><button type="button" className="icon-button" title="Emoji"><Smile size={19} /></button><button type="button" className="icon-button" title="Attachments (coming later)" disabled><Paperclip size={18} /></button></div><textarea value={draft} onChange={(e) => setDraft(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); void sendMessage(e as unknown as FormEvent); } }} placeholder="Write a message…" rows={1} /><button className="send-button" disabled={!draft.trim() || sending} title="Send message"><Send size={17} /></button></form>
          </> : <div className="chat-empty"><div className="chat-empty-icon"><MessageCircle size={28} /></div><h2>Your conversations, all together</h2><p>Select a conversation to read messages and reply.</p></div>}
        </section>
        <aside className="details-panel">
          <div className="details-heading"><strong>Conversation details</strong><button className="icon-button"><MoreHorizontal size={18} /></button></div>
          {selected ? <><div className="profile-card"><div className="contact-avatar profile">{initials(selected.title)}</div><h3>{selected.title}</h3><span>{selected.group_id ? selected.chat_id : contactLabel(selected.chat_id)}</span><span className="account-chip">{selected.account_name}</span></div><div className="details-section"><label>ASSIGNED TO</label><select value={selected.assigned_user_id ?? ""} onChange={(e) => void assign(e.target.value)}><option value="">Unassigned</option>{users.map((u) => <option key={u.id} value={u.id}>{u.name}</option>)}</select></div><div className="details-section"><label>DEPARTMENT</label><div className="detail-value">{selected.department_name || "No department"}</div></div><div className="details-section"><label>CONVERSATION</label><div className="detail-value">{selected.status === "open" ? "Open" : "Archived"}</div><button className="text-action" onClick={() => void archive()}><Archive size={15} /> {selected.status === "open" ? "Archive conversation" : "Reopen conversation"}</button></div><div className="details-section"><label>QUICK INFO</label><div className="detail-value">Last activity <strong>{formatTime(selected.last_message_at)}</strong></div><div className="detail-value">Unread messages <strong>{selected.unread_count}</strong></div></div></> : <div className="empty-state details-empty"><CircleUserRound size={24} /><span>Select a conversation to view details.</span></div>}
        </aside>
      </section>
    </div>
  );
}
