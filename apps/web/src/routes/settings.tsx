import { useEffect, useState } from "react";
import { createFileRoute } from "@tanstack/react-router";
import { AppShell } from "../components/layout/app-shell";
import { api, User } from "../lib/api";

type Department = { id: number; name: string; description: string; status: string };
export const Route = createFileRoute("/settings")({ component: SettingsRoute });
function SettingsRoute() {
  const [users, setUsers] = useState<User[]>([]);
  const [departments, setDepartments] = useState<Department[]>([]);
  const [error, setError] = useState("");
  useEffect(() => {
    Promise.all([api.get<{ users: User[] }>("/auth/users"), api.get<{ departments: Department[] }>("/organization/departments")])
      .then(([u, d]) => { setUsers(u.users); setDepartments(d.departments); })
      .catch((e) => setError(e.message));
  }, []);
  return <AppShell><div className="content-page"><header className="page-topbar"><div><p className="eyebrow">WORKSPACE</p><h1>Settings</h1><p className="muted">People and departments in your workspace.</p></div></header>{error && <div className="inline-error">{error}</div>}<div className="settings-grid"><section className="data-card"><div className="card-heading"><h2>Team members</h2><span>{users.length}</span></div><table><thead><tr><th>Name</th><th>Email</th></tr></thead><tbody>{users.map((u) => <tr key={u.id}><td data-label="Name"><strong>{u.name}</strong></td><td data-label="Email">{u.email}</td></tr>)}</tbody></table></section><section className="data-card"><div className="card-heading"><h2>Departments</h2><span>{departments.length}</span></div><table><thead><tr><th>Name</th><th>Status</th></tr></thead><tbody>{departments.map((d) => <tr key={d.id}><td data-label="Name"><strong>{d.name}</strong><small className="table-subtitle">{d.description}</small></td><td data-label="Status"><span className={d.status === "active" ? "pill-success" : "pill-muted"}>{d.status}</span></td></tr>)}</tbody></table></section></div></div></AppShell>;
}
