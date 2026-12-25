import { useEffect, useState } from "react";
import { createFileRoute } from "@tanstack/react-router";
import { RefreshCw, Search, Users, UserRound } from "lucide-react";
import { AppShell } from "../components/layout/app-shell";
import { api, ChatGroup, WhatsAppAccount } from "../lib/api";

export const Route = createFileRoute("/groups")({ component: GroupsRoute });

function GroupsRoute() {
  const [items, setItems] = useState<ChatGroup[]>([]);
  const [accounts, setAccounts] = useState<WhatsAppAccount[]>([]);
  const [accountID, setAccountID] = useState("");
  const [search, setSearch] = useState("");
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const [loading, setLoading] = useState(true);
  const [syncing, setSyncing] = useState(false);\n  const [syncingGroupID, setSyncingGroupID] = useState<number | null>(null);

  async function loadGroups() {
    const result = await api.get<{ groups: ChatGroup[] }>("/groups?limit=100");
    setItems(result.groups);
  }

  useEffect(() => {
    let active = true;
    Promise.all([
      api.get<{ groups: ChatGroup[] }>("/groups?limit=100"),
      api.get<{ accounts: WhatsAppAccount[] }>("/accounts?limit=100"),
    ])
      .then(([groupResult, accountResult]) => {
        if (!active) return;
        setItems(groupResult.groups);
        setAccounts(accountResult.accounts);
        const connected = accountResult.accounts.find((account) => account.status === "connected");
        if (connected) setAccountID(String(connected.id));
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
    [item.subject, item.external_id, item.account_name]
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
          <div style={{ display: "flex", alignItems: "center", gap: 9 }}>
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
          </div>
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
        {connectedAccounts.length === 0 && !loading && (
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
          <span>{filtered.length} groups</span>
        </div>

        <div className="data-card">
          <table>
            <thead>
              <tr>
                <th>Group</th>
                <th>WhatsApp ID</th>
                <th>Account</th>
                <th>Status</th>\n                <th>Members / Contacts</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((group) => (
                <tr key={group.id}>
                  <td>
                    <strong>{group.subject}</strong>
                  </td>
                  <td>{group.external_id}</td>
                  <td>{group.account_name || "—"}</td>
                  <td>
                    <span className={group.status === "active" ? "pill-success" : "pill-muted"}>
                      {group.status}
                    </span>
                  </td>
                  <td>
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
      </div>
    </AppShell>
  );
}
