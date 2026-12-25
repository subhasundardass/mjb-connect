import { useEffect, useState } from "react";
import { createFileRoute } from "@tanstack/react-router";
import { Search, UserRoundPlus } from "lucide-react";
import { AppShell } from "../components/layout/app-shell";
import { api, Contact } from "../lib/api";

export const Route = createFileRoute("/contacts")({ component: ContactsRoute });
function ContactsRoute() {
  const [items, setItems] = useState<Contact[]>([]);
  const [search, setSearch] = useState("");
  const [error, setError] = useState("");
  useEffect(() => { api.get<{ contacts: Contact[] }>("/contacts?limit=100").then((r) => setItems(r.contacts)).catch((e) => setError(e.message)); }, []);
  const filtered = items.filter((item) => [item.display_name, item.phone_e164, item.company_name].join(" ").toLowerCase().includes(search.toLowerCase()));
  return <AppShell><div className="content-page"><header className="page-topbar"><div><p className="eyebrow">DIRECTORY</p><h1>Contacts</h1><p className="muted">Your customer and business contact directory.</p></div><button className="button button-primary"><UserRoundPlus size={16} /> Add contact</button></header>{error && <div className="inline-error">{error}</div>}<div className="table-toolbar"><div className="search-box"><Search size={16} /><input value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Search contacts" /></div><span>{filtered.length} contacts</span></div><div className="data-card"><table><thead><tr><th>Name</th><th>Phone</th><th>Company</th><th>Email</th><th>Status</th></tr></thead><tbody>{filtered.map((c) => <tr key={c.id}><td><strong>{c.display_name}</strong></td><td>{c.phone_e164 || "—"}</td><td>{c.company_name || "—"}</td><td>{c.email || "—"}</td><td><span className={c.status === "active" ? "pill-success" : "pill-muted"}>{c.status}</span></td></tr>)}</tbody></table>{filtered.length === 0 && <div className="table-empty">No contacts found.</div>}</div></div></AppShell>;
}
