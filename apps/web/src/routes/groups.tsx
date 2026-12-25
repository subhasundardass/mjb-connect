import { useEffect, useState } from "react";
import { createFileRoute } from "@tanstack/react-router";
import { Search, Users } from "lucide-react";
import { AppShell } from "../components/layout/app-shell";
import { api, ChatGroup } from "../lib/api";

export const Route = createFileRoute("/groups")({ component: GroupsRoute });
function GroupsRoute() {
  const [items, setItems] = useState<ChatGroup[]>([]);
  const [search, setSearch] = useState("");
  const [error, setError] = useState("");
  useEffect(() => { api.get<{ groups: ChatGroup[] }>("/groups?limit=100").then((r) => setItems(r.groups)).catch((e) => setError(e.message)); }, []);
  const filtered = items.filter((item) => [item.subject, item.external_id].join(" ").toLowerCase().includes(search.toLowerCase()));
  return <AppShell><div className="content-page"><header className="page-topbar"><div><p className="eyebrow">WHATSAPP</p><h1>Groups</h1><p className="muted">Browse synchronized WhatsApp groups.</p></div><button className="button button-secondary"><Users size={16} /> Sync groups</button></header>{error && <div className="inline-error">{error}</div>}<div className="table-toolbar"><div className="search-box"><Search size={16} /><input value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Search groups" /></div><span>{filtered.length} groups</span></div><div className="data-card"><table><thead><tr><th>Group</th><th>WhatsApp ID</th><th>Account</th><th>Status</th></tr></thead><tbody>{filtered.map((g) => <tr key={g.id}><td><strong>{g.subject}</strong></td><td>{g.external_id}</td><td>{g.account_name || "—"}</td><td><span className="pill-success">{g.status}</span></td></tr>)}</tbody></table>{filtered.length === 0 && <div className="table-empty">No groups found.</div>}</div></div></AppShell>;
}
