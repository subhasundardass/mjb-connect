import { useEffect, useState } from "react";
import { createFileRoute } from "@tanstack/react-router";
import { RefreshCw, Search, Users, UserRound } from "lucide-react";
import { AppShell } from "../components/layout/app-shell";
import { api, ChatGroup, WhatsAppAccount, User } from "../lib/api";

export const Route = createFileRoute("/groups")({ component: GroupsRoute });

function GroupsRoute() {
  const [items, setItems] = useState<ChatGroup[]>([]);
  const [accounts, setAccounts] = useState<WhatsAppAccount[]>([]);
  const [accountID, setAccountID] = useState("");
  const [search, setSearch] = useState("");
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const [loading, setLoading] = useState(true);
  const [syncing, setSyncing] = useState(false);
  const [syncingGroupID, setSyncingGroupID] = useState<number | null>(null);
  const [canAssign, setCanAssign] = useState(false);
  const [canManageGroups, setCanManageGroups] = useState(false);
  const [users, setUsers] = useState<User[]>([]);
  const [accessGroup, setAccessGroup] = useState<ChatGroup | null>(null);
  const [assignedUserIDs, setAssignedUserIDs] = useState<number[]>([]);
  const [savingAccess, setSavingAccess] = useState(false);
  const [categories, setCategories] = useState<{ id: number; name: string; group_count: number }[]>([]);
  const [categoryFilter, setCategoryFilter] = useState("all");
  const [newCategoryName, setNewCategoryName] = useState("");
  const [showCategories, setShowCategories] = useState(false);
  const [savingCategory, setSavingCategory] = useState(false);

  async function loadGroups() {
    const result = await api.get<{ groups: ChatGroup[] }>("/groups?limit=100");
    setItems(result.groups);
  }

  useEffect(() => {
    let active = true;
    Promise.all([
      api.get<{ groups: ChatGroup[] }>("/groups?limit=100"),
      api.get<{ permissions: string[] }>("/auth/permissions"),
    ])
      .then(async ([groupResult, permissionResult]) => {
        if (!active) return;
        setItems(groupResult.groups);
        if (permissionResult.permissions.includes("accounts.read")) {
          const accountResult = await api.get<{ accounts: WhatsAppAccount[] }>("/accounts?limit=100");
          if (active) {
            setAccounts(accountResult.accounts);
            const connected = accountResult.accounts.find((account) => account.status === "connected");
            if (connected) setAccountID(String(connected.id));
          }
        }
        const allowed = permissionResult.permissions.includes("groups.assign");
        if (permissionResult.permissions.includes("groups.categories.manage")) {
          const categoryResult = await api.get<{ categories: { id: number; name: string; group_count: number }[] }>("/groups/categories");
          if (active) setCategories(categoryResult.categories);
        }
        setCanAssign(allowed);
        setCanManageGroups(permissionResult.permissions.includes("groups.manage"));
        if (allowed) {
          const userResult = await api.get<{ users: User[] }>("/auth/users");
          if (active) setUsers(userResult.users.filter((user) => user.status === "active"));
        }
      })
      .catch((e) => {
        if (active) setError(e instanceof Error ? e.message : "Could not load groups");
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, []);

  async function syncGroups() {
    if (!accountID || syncing) return;
    setError("");
    setMessage("");
    setSyncing(true);
    try {
      const result = await api.post<{ groups_synced: number; active_groups: number }>(
        `/accounts/${accountID}/groups/sync`,
      );
      await loadGroups();
      setMessage(
        `Sync complete: ${result.groups_synced} groups processed; ${result.active_groups} active groups.`,
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not synchronize groups");
    } finally {
      setSyncing(false);
    }
  }

  async function openGroupAccess(group: ChatGroup) {
    setError("");
    setMessage("");
    try {
      const result = await api.get<{ assignments: { user_id: number }[] }>("/groups/" + group.id + "/access");
      setAssignedUserIDs(result.assignments.map((item) => item.user_id));
      setAccessGroup(group);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load group access");
    }
  }

  async function saveGroupAccess() {
    if (!accessGroup || savingAccess) return;
    setSavingAccess(true);
    setError("");
    setMessage("");
    try {
      await api.put("/groups/" + accessGroup.id + "/access", { user_ids: assignedUserIDs });
      setMessage("Access updated for " + accessGroup.subject + ".");
      setAccessGroup(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save group access");
    } finally {
      setSavingAccess(false);
    }
  }

  async function changeGroupCategory(group: ChatGroup, value: string) {
    setError(""); setMessage("");
    try {
      await api.patch(`/groups/${group.id}/category`, { category_id: value ? Number(value) : null });
      await loadGroups();
      const result = await api.get<{ categories: { id: number; name: string; group_count: number }[] }>("/groups/categories");
      setCategories(result.categories);
      setMessage(`Category updated for ${group.subject}.`);
    } catch (e) { setError(e instanceof Error ? e.message : "Could not update group category"); }
  }

  async function createCategory() {
    if (!newCategoryName.trim() || savingCategory) return;
    setSavingCategory(true); setError("");
    try {
      await api.post("/groups/categories", { name: newCategoryName.trim() });
      const result = await api.get<{ categories: { id: number; name: string; group_count: number }[] }>("/groups/categories");
      setCategories(result.categories); setNewCategoryName(""); setMessage("Category created.");
    } catch (e) { setError(e instanceof Error ? e.message : "Could not create category"); }
    finally { setSavingCategory(false); }
  }

  async function deleteCategory(category: { id: number; name: string }) {
    if (!window.confirm(`Delete category “${category.name}”? Groups will become Uncategorised; their access permissions will not change.`)) return;
    setError("");
    try {
      await api.delete(`/groups/categories/${category.id}`);
      setCategories((current) => current.filter((item) => item.id !== category.id));
      await loadGroups(); setMessage(`Category ${category.name} deleted.`);
    } catch (e) { setError(e instanceof Error ? e.message : "Could not delete category"); }
  }

  async function syncGroupMembers(group: ChatGroup) {
    if (syncingGroupID !== null) return;
    setError("");
    setMessage("");
    setSyncingGroupID(group.id);
    try {
      const result = await api.post<{
        members_synced: number;
        contacts_created: number;
        contacts_linked: number;
      }>(`/groups/${group.id}/sync-members`);
      setMessage(
        `${group.subject}: ${result.members_synced} members synced; ${result.contacts_created} contacts created; ${result.contacts_linked} contacts linked.`,
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not synchronize group members and contacts");
    } finally {
      setSyncingGroupID(null);
    }
  }

  const connectedAccounts = accounts.filter((account) => account.status === "connected");
  const filtered = items.filter((item) =>
    (categoryFilter === "all" || (categoryFilter === "uncategorised" ? !item.category_id : String(item.category_id) === categoryFilter)) &&
    [item.subject, item.external_id, item.account_name, item.category_name]
      .join(" ")
      .toLowerCase()
      .includes(search.toLowerCase()),
  );

  return (
    <AppShell>
      <div className="content-page">
        <header className="page-topbar">
          <div>
            <p className="eyebrow">WHATSAPP</p>
            <h1>Groups</h1>
            <p className="muted">Browse and synchronize WhatsApp groups.</p>
          </div>
          {canManageGroups && <div style={{ display: "flex", alignItems: "center", gap: 9 }}>
            <select
              aria-label="WhatsApp account for group synchronization"
              value={accountID}
              onChange={(event) => {
                setAccountID(event.target.value);
                setMessage("");
              }}
              disabled={syncing || connectedAccounts.length === 0}
              style={{
                height: 37,
                maxWidth: 220,
                border: "1px solid #dce2e9",
                borderRadius: 8,
                background: "#fff",
                color: "#364256",
                padding: "0 9px",
                fontSize: 12,
              }}
            >
              <option value="">Select connected account</option>
              {connectedAccounts.map((account) => (
                <option key={account.id} value={account.id}>
                  {account.name}
                </option>
              ))}
            </select>
            <button
              className="button button-secondary"
              onClick={() => void syncGroups()}
              disabled={!accountID || syncing}
            >
              <RefreshCw size={15} className={syncing ? "animate-spin" : undefined} />
              {syncing ? "Syncing..." : "Sync groups"}
            </button>
          </div>}
        </header>

        {error && <div className="inline-error">{error}</div>}
        {message && (
          <div
            role="status"
            style={{
              padding: "9px 12px",
              marginBottom: 12,
              border: "1px solid #cce9dc",
              borderRadius: 7,
              background: "#effaf4",
              color: "#18734f",
              fontSize: 11,
            }}
          >
            {message}
          </div>
        )}
        {canManageGroups && connectedAccounts.length === 0 && !loading && (
          <div className="inline-error">
            No connected WhatsApp accounts. Connect an account before synchronizing groups.
          </div>
        )}

        <div className="table-toolbar">
          <div className="search-box">
            <Search size={16} />
            <input
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder="Search groups"
            />
          </div>
          <select aria-label="Filter groups by category" value={categoryFilter} onChange={(event) => setCategoryFilter(event.target.value)} style={{ height: 37, border: "1px solid #dce2e9", borderRadius: 8, background: "#fff", color: "#364256", padding: "0 9px", fontSize: 12 }}>
            <option value="all">All categories</option>
            <option value="uncategorised">Uncategorised</option>
            {Array.from(new Map(items.filter((item) => item.category_id).map((item) => [item.category_id, item.category_name])).entries()).map(([id, name]) => <option key={id} value={String(id)}>{name}</option>)}
          </select>
          {canAssign && <button className="button button-secondary" onClick={() => setShowCategories(true)}>Manage categories</button>}
          <span>{filtered.length} groups</span>
        </div>

        <div className="data-card">
          <table>
            <thead>
              <tr>
                <th>Group</th>
                <th>Category</th>
                <th>WhatsApp ID</th>
                <th>Account</th>
                <th>Status</th>
                <th>Members</th>
                {canManageGroups && <th>Sync</th>}
                {canAssign && <th>Access</th>}
              </tr>
            </thead>
            <tbody>
              {filtered.map((group) => (
                <tr key={group.id}>
                  <td data-label="Group">
                    <strong>{group.subject}</strong>
                  </td>
                  <td data-label="Category">{canAssign ? <select aria-label={`Category for ${group.subject}`} value={group.category_id ? String(group.category_id) : ""} onChange={(event) => void changeGroupCategory(group, event.target.value)} style={{ maxWidth: 170, height: 32, border: "1px solid #dce2e9", borderRadius: 7, padding: "0 7px", background: "#fff", fontSize: 11 }}><option value="">Uncategorised</option>{categories.map((category) => <option key={category.id} value={category.id}>{category.name}</option>)}</select> : <span className="pill-muted">{group.category_name || "Uncategorised"}</span>}</td>
                  <td data-label="WhatsApp ID">{group.external_id}</td>
                  <td data-label="Account">{group.account_name || "—"}</td>
                  <td data-label="Status">
                    <span className={group.status === "active" ? "pill-success" : "pill-muted"}>
                      {group.status}
                    </span>
                  </td>
                  <td data-label="Members">{group.member_count ?? 0}</td>
                  {canManageGroups && (
                    <td data-label="Sync">
                      <button
                        className="button button-secondary"
                        onClick={() => void syncGroupMembers(group)}
                        disabled={syncingGroupID !== null || group.status !== "active"}
                        title="Sync group members and import missing contacts"
                      >
                        <UserRound size={14} />
                        {syncingGroupID === group.id ? "Syncing..." : "Sync members"}
                      </button>
                    </td>
                  )}
                  {canAssign && (
                    <td data-label="Access"><button className="button button-secondary" onClick={() => void openGroupAccess(group)}>Manage access</button></td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
          {loading ? (
            <div className="table-empty">Loading groups...</div>
          ) : filtered.length === 0 ? (
            <div className="table-empty">
              <Users size={18} />
              <div>No groups found.</div>
            </div>
          ) : null}
        </div>
        {showCategories && (\n          <div className="contact-modal" role="presentation" onClick={() => setShowCategories(false)}>\n            <section className="contact-dialog" role="dialog" aria-modal="true" aria-labelledby="group-categories-title" onClick={(event) => event.stopPropagation()}>\n              <header className="contact-dialog-header"><div><p className="eyebrow">GROUP ORGANISATION</p><h2 id="group-categories-title">Manage categories</h2><p className="muted">Categories organise groups only; they never change employee access.</p></div><button className="icon-button" onClick={() => setShowCategories(false)} aria-label="Close">×</button></header>\n              <div style={{ display: "flex", gap: 8, padding: "16px 20px" }}><input value={newCategoryName} onChange={(event) => setNewCategoryName(event.target.value)} placeholder="New category name" maxLength={60} style={{ flex: 1, minWidth: 0, height: 38, border: "1px solid #dce2e9", borderRadius: 7, padding: "0 10px", fontSize: 12 }} /><button className="button button-primary" onClick={() => void createCategory()} disabled={!newCategoryName.trim() || savingCategory}>{savingCategory ? "Saving..." : "Add"}</button></div>\n              <div className="group-access-list" style={{ margin: "0 20px 18px", maxHeight: "45vh" }}>{categories.map((category) => <div key={category.id} style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 10, padding: "11px 12px", borderBottom: "1px solid #edf0f3" }}><span style={{ fontSize: 12, color: "#344054", fontWeight: 650 }}>{category.name}<small style={{ display: "block", color: "#8793a2", fontWeight: 400, marginTop: 3 }}>{category.group_count} groups</small></span><button className="button button-secondary button-small" onClick={() => void deleteCategory(category)}>Delete</button></div>)}{categories.length === 0 && <div className="table-empty">No categories yet. Add your first category above.</div>}</div>\n            </section>\n          </div>\n        )}\n        {accessGroup && (
          <div className="contact-modal" role="presentation" onClick={() => setAccessGroup(null)}>
            <section className="contact-dialog group-access-dialog" role="dialog" aria-modal="true" aria-labelledby="group-access-title" onClick={(event) => event.stopPropagation()}>
              <header className="contact-dialog-header">
                <div><p className="eyebrow">GROUP SECURITY</p><h2 id="group-access-title">Manage group access</h2><p className="muted">{accessGroup.subject}</p></div>
                <button className="icon-button" onClick={() => setAccessGroup(null)} aria-label="Close">×</button>
              </header>
              <p className="muted">Only selected employees can view this group and its messages. Administrators with unrestricted access can still view all groups.</p>
              <div className="group-access-list">
                {users.map((user) => (
                  <label key={user.id} className="group-access-user">
                    <input type="checkbox" checked={assignedUserIDs.includes(user.id)}
                      onChange={(event) => setAssignedUserIDs((current) => event.target.checked ? [...current, user.id] : current.filter((id) => id !== user.id))} />
                    <span><strong>{user.name}</strong><small>{user.email}</small></span>
                  </label>
                ))}
                {users.length === 0 && <div className="table-empty">No active users found.</div>}
              </div>
              <footer className="contact-dialog-actions">
                <button className="button button-secondary" onClick={() => setAccessGroup(null)} disabled={savingAccess}>Cancel</button>
                <button className="button button-primary" onClick={() => void saveGroupAccess()} disabled={savingAccess}>{savingAccess ? "Saving..." : "Save access"}</button>
              </footer>
            </section>
          </div>
        )}
      </div>
    </AppShell>
  );
}
