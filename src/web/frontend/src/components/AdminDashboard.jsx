import { useEffect, useState } from 'react'
import AdminUsers from './AdminUsers'
import { fetchServerMediaAdmin, saveServerMediaAdmin } from '../lib/api'

const inputClass = 'w-full bg-surface border border-ui-border text-white rounded-[6px] px-3 py-2 text-[13px] outline-none focus:border-accent'

function ServerMediaSettings() {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [configured, setConfigured] = useState(false)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [clear, setClear] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  useEffect(() => {
    fetchServerMediaAdmin()
      .then(data => {
        setUsername(data.username || '')
        setConfigured(!!data.password_configured)
      })
      .catch(err => setError(err.message || 'Could not load server media settings'))
      .finally(() => setLoading(false))
  }, [])

  async function submit(e) {
    e.preventDefault()
    setSaving(true)
    setError('')
    setNotice('')
    try {
      await saveServerMediaAdmin(username.trim(), password, clear)
      setPassword('')
      setClear(false)
      if (clear) {
        setUsername('')
        setConfigured(false)
        setNotice('Server-wide Navidrome administrator credentials cleared.')
      } else {
        setConfigured(true)
        setNotice('Server-wide Navidrome administrator credentials saved.')
      }
    } catch (err) {
      setError(err.message || 'Could not save server media settings')
    } finally {
      setSaving(false)
    }
  }

  return (
    <section className="mt-6 rounded-xl border border-ui-border bg-surface/70 p-4">
      <h2 className="text-[16px] font-semibold text-white">Navidrome server integration</h2>
      <p className="text-[12px] text-muted mt-1 leading-relaxed">
        Optional server-wide credentials used only to request Navidrome library scans after downloads. Individual users continue to use their own Navidrome accounts. These credentials are never stored in personal tenant settings or shown to users.
      </p>
      {loading ? (
        <p className="text-[12px] text-muted mt-4">Loading server settings…</p>
      ) : (
        <form onSubmit={submit} className="mt-4 flex flex-col gap-3 max-w-[560px]">
          <label className="text-[12px] text-muted flex flex-col gap-1.5">
            Navidrome administrator username
            <input className={inputClass} value={username} onChange={e => setUsername(e.target.value)} autoComplete="off" disabled={clear} />
          </label>
          <label className="text-[12px] text-muted flex flex-col gap-1.5">
            Navidrome administrator password
            <input className={inputClass} type="password" value={password} onChange={e => setPassword(e.target.value)} autoComplete="new-password" placeholder={configured ? 'Saved password — leave blank to keep it' : 'Enter administrator password'} disabled={clear} />
          </label>
          <p className="text-[11px] text-muted">{configured ? 'Credentials configured. A blank password preserves the saved password.' : 'No server administrator credentials configured. Without them, users whose Navidrome accounts cannot start scans will rely on Navidrome’s own library scanning schedule.'}</p>
          {configured && (
            <label className="flex items-center gap-2 text-[12px] text-muted">
              <input type="checkbox" checked={clear} onChange={e => setClear(e.target.checked)} />
              Clear saved server administrator credentials
            </label>
          )}
          {error && <p className="text-[12px] text-danger">{error}</p>}
          {notice && <p className="text-[12px] text-accent">{notice}</p>}
          <div>
            <button type="submit" disabled={saving || (!clear && (!username.trim() || (!configured && !password.trim())))} className="rounded-full bg-accent text-black px-5 py-2.5 text-[11px] font-bold uppercase tracking-wider disabled:opacity-40">
              {saving ? 'Saving…' : clear ? 'Clear credentials' : 'Save server credentials'}
            </button>
          </div>
        </form>
      )}
    </section>
  )
}

export default function AdminDashboard({ onLogout }) {
  return (
    <div className="min-h-screen bg-bg text-white">
      <div className="max-w-[980px] mx-auto px-6 pb-12">
        <header className="flex items-center gap-4 py-5 border-b border-ui-border">
          <span className="text-[16px] font-bold tracking-tight text-accent">Explo</span>
          <span className="text-[12px] text-muted flex-1">Server administration</span>
          <button onClick={onLogout} className="text-[12px] text-muted hover:text-white">Sign out</button>
        </header>
        <section className="mt-8">
          <h1 className="text-[25px] font-bold">Server management</h1>
          <p className="text-[13px] text-muted mt-2">This account manages Explo users and server-wide settings. It has no personal music library, catalogue database, discovery profile or personal integration credentials.</p>
          <p className="text-[12px] text-muted mt-3">Personal music folders are created automatically from each account username. No user needs to select or enter a filesystem path.</p>
        </section>
        <ServerMediaSettings />
        <AdminUsers />
      </div>
    </div>
  )
}
