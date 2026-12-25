import { useEffect, useState, type FormEvent } from "react";
import { createFileRoute } from "@tanstack/react-router";
import { Pencil, Plus, Search, UserRoundPlus, X } from "lucide-react";
import { AppShell } from "../components/layout/app-shell";
import { api, Contact } from "../lib/api";

type ContactForm = {
  display_name: string;
  phone_e164: string;
  email: string;
  company_name: string;
  notes: string;
};

const emptyForm: ContactForm = {
  display_name: "",
  phone_e164: "",
  email: "",
  company_name: "",
  notes: "",
};

export const Route = createFileRoute("/contacts")({ component: ContactsRoute });

function ContactsRoute() {
  const [items, setItems] = useState<Contact[]>([]);
  const [search, setSearch] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [dialogOpen, setDialogOpen] = useState(false);
  const [editing, setEditing] = useState<Contact | null>(null);
  const [form, setForm] = useState<ContactForm>(emptyForm);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState("");

  async function loadContacts() {
    setLoading(true);
    setError("");
    try {
      const response = await api.get<{ contacts: Contact[] }>("/contacts?status=all&limit=100");
      setItems(response.contacts);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load contacts");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void loadContacts();
  }, []);

  function openCreate() {
    setEditing(null);
    setForm(emptyForm);
    setFormError("");
    setDialogOpen(true);
  }

  function openEdit(contact: Contact) {
    setEditing(contact);
    setForm({
      display_name: contact.display_name,
      phone_e164: contact.phone_e164 ?? "",
      email: contact.email ?? "",
      company_name: contact.company_name ?? "",
      notes: contact.notes ?? "",
    });
    setFormError("");
    setDialogOpen(true);
  }

  function closeDialog() {
    if (saving) return;
    setDialogOpen(false);
    setEditing(null);
    setForm(emptyForm);
    setFormError("");
  }

  async function submitForm(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setFormError("");
    const payload = {
      display_name: form.display_name.trim(),
      phone_e164: form.phone_e164.trim(),
      email: form.email.trim(),
      company_name: form.company_name.trim(),
      notes: form.notes.trim(),
    };
    if (!payload.display_name) {
      setFormError("Name is required.");
      return;
    }
    if (payload.phone_e164 && !/^\+[1-9][0-9]{7,14}$/.test(payload.phone_e164.replace(/[ () .-]/g, ""))) {
      setFormError("Use international format, e.g. +919876543210.");
      return;
    }

    setSaving(true);
    try {
      if (editing) {
        await api.put(`/contacts/${editing.id}`, payload);
      } else {
        await api.post("/contacts/", payload);
      }
      setDialogOpen(false);
      setEditing(null);
      setForm(emptyForm);
      await loadContacts();
    } catch (e) {
      setFormError(e instanceof Error ? e.message : "Could not save contact");
    } finally {
      setSaving(false);
    }
  }

  const filtered = items.filter((item) =>
    [item.display_name, item.phone_e164, item.company_name, item.email]
      .join(" ")
      .toLowerCase()
      .includes(search.toLowerCase()),
  );

  return (
    <AppShell>
      <div className="content-page">
        <header className="page-topbar">
          <div>
            <p className="eyebrow">DIRECTORY</p>
            <h1>Contacts</h1>
            <p className="muted">Your customer and business contact directory.</p>
          </div>
          <button className="button button-primary" onClick={openCreate}>
            <UserRoundPlus size={16} /> Add contact
          </button>
        </header>

        {error && <div className="inline-error">{error}<button onClick={() => void loadContacts()}>Retry</button></div>}

        <div className="table-toolbar">
          <div className="search-box">
            <Search size={16} />
            <input value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Search contacts" />
          </div>
          <span>{filtered.length} contacts</span>
        </div>

        <div className="data-card">
          <table>
            <thead>
              <tr><th>Name</th><th>Phone</th><th>Company</th><th>Email</th><th>Status</th><th> </th></tr>
            </thead>
            <tbody>
              {filtered.map((contact) => (
                <tr key={contact.id}>
                  <td data-label="Name"><strong>{contact.display_name}</strong></td>
                  <td data-label="Phone">{contact.phone_e164 || "—"}</td>
                  <td data-label="Company">{contact.company_name || "—"}</td>
                  <td data-label="Email">{contact.email || "—"}</td>
                  <td data-label="Status"><span className={contact.status === "active" ? "pill-success" : "pill-muted"}>{contact.status}</span></td>
                  <td data-label="Actions"><button className="button button-secondary button-small" onClick={() => openEdit(contact)} aria-label={`Edit ${contact.display_name}`}><Pencil size={13} /> Edit</button></td>
                </tr>
              ))}
            </tbody>
          </table>
          {loading ? <div className="table-empty">Loading contacts…</div> : filtered.length === 0 ? <div className="table-empty">No contacts found.</div> : null}
        </div>
      </div>

      {dialogOpen && (
        <div className="contact-modal" role="presentation" onMouseDown={(event) => { if (event.target === event.currentTarget) closeDialog(); }}>
          <section className="contact-dialog" role="dialog" aria-modal="true" aria-labelledby="contact-dialog-title">
            <header className="contact-dialog-header">
              <div>
                <h2 id="contact-dialog-title">{editing ? "Edit contact" : "Add contact"}</h2>
                <p>Contact details for your business directory.</p>
              </div>
              <button className="icon-button" onClick={closeDialog} aria-label="Close" disabled={saving}><X size={18} /></button>
            </header>
            <form className="contact-form" onSubmit={submitForm}>
              <label>Full name <span>*</span><input autoFocus required maxLength={200} value={form.display_name} onChange={(e) => setForm({ ...form, display_name: e.target.value })} placeholder="Contact name" /></label>
              <label>Phone number<input type="tel" value={form.phone_e164} onChange={(e) => setForm({ ...form, phone_e164: e.target.value })} placeholder="+919876543210" /><small>Include country code in international format.</small></label>
              <label>Email address<input type="email" maxLength={255} value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} placeholder="name@company.com" /></label>
              <label>Company<input maxLength={200} value={form.company_name} onChange={(e) => setForm({ ...form, company_name: e.target.value })} placeholder="Company name" /></label>
              <label>Notes<textarea maxLength={10000} rows={3} value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} placeholder="Additional information (optional)" /></label>
              {formError && <div className="form-error">{formError}</div>}
              <footer className="contact-dialog-actions">
                <button type="button" className="button button-secondary" onClick={closeDialog} disabled={saving}>Cancel</button>
                <button type="submit" className="button button-primary" disabled={saving}><Plus size={15} /> {saving ? "Saving…" : editing ? "Save changes" : "Create contact"}</button>
              </footer>
            </form>
          </section>
        </div>
      )}
    </AppShell>
  );
}
