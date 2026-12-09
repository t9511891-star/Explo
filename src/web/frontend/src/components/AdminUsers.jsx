import { useCallback, useEffect, useState } from 'react'
import {
  createManagedUser,
  fetchManagedUsers,
  provisionUserTenant,
  setManagedUserEnabled,
} from '../lib/api'

const inputClass = 'w-full bg-surface border border-ui-border text-white rounded-[6px] px-3 py-2 text-[13px] outline-none focus:border-accent'

export default function AdminUsers() {
  const [users, setUsers] = useState([])
  const [username, setUsername] = useState('')
  const [temporaryPassword, setTemporaryPassword] = useState('')
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  const refresh = useCallback(async () => {
    setLoading(true)
    try {
      const data = await fetchManagedUsers()
      setUsers(data.users || [])
    } catch (err) {
      setError(err.message || 'Could not load user accounts')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { refresh() }, [refresh])

  async function handleCreate(e) {
    e.preventDefault()
    setBusy('create')
    setError('')
    setNotice('')
    try {
      await createManagedUser(username.trim(), temporaryPassword)
      setUsername('')
      setTemporaryPassword('')
      setNotice('Account created. Provision its private environment; the user will choose their own approved music folder when they sign in.')
      await refresh()
    } catch (err) {
      setError(err.message || 'Could not create account')
    } finally {
      setBusy('')
    }
  }

  async function handleProvision(user) {
    setBusy(user.id)
    setError('')
    setNotice('')
    try {
      await provisionUserTenant(user.id)
      setNotice('Private database and folders provisioned for ' + user.username + '. They can now choose their own music folder when signing in.')
      await refresh()
    } catch (err) {
      setError(err.message || 'Could not provision user environment')
    } finally {
      setBusy('')
    }
  }

  async function handleEnabled(user) {
    setBusy(user.id)
    setError('')
    setNotice('')
    try {
      await setManagedUserEnabled(user.id, !user.enabled)
      await refresh()
    } catch (err) {
      setError(err.message || 'Could not update account')
    } finally {
      setBusy('')
    }
  }

  return (
    <section className="mt-6 flex flex-col gap-6">
      <div>
        <h2 className="text-[20px] font-bold text-white">User management</h2>
        <p className="text-[13px] text-muted mt-1">Create accounts and provision a separate data directory and catalogue database for each user. Personal service credentials remain private to each account.</p>
      </div>

      <div className="rounded-xl border border-ui-border bg-surface/70 p-4">
        <h3 className="text-[14px] font-semibold text-white mb-3">Create user account</h3>
        <form onSubmit={handleCreate} className="grid grid-cols-1 sm:grid-cols-[1fr_1fr_auto] gap-3 items-end">
          <label className="text-[12px] text-muted flex flex-col gap-1.5">
            Username
            <input className={inputClass} value={username} onChange={e => setUsername(e.target.value)} minLength={3} maxLength={64} autoComplete="off" required />
          </label>
          <label className="text-[12px] text-muted flex flex-col gap-1.5">
            Temporary password (12+ characters)
            <input className={inputClass} type="password" value={temporaryPassword} onChange={e => setTemporaryPassword(e.target.value)} minLength={12} autoComplete="new-password" required />
          </label>
          <button type="submit" disabled={busy !== '' || !username.trim() || temporaryPassword.length < 12} className="rounded-full bg-accent text-black px-5 py-2.5 text-[12px] font-bold uppercase tracking-wider disabled:opacity-40">
            {busy === 'create' ? 'Creating…' : 'Create account'}
          </button>
        </form>
      </div>

      {error && <p className="text-[13px] text-danger">{error}</p>}
      {notice && <p className="text-[13px] text-accent">{notice}</p>}

      <div>
        <div className="flex items-center justify-between mb-3">
          <h3 className="text-[14px] font-semibold text-white">Accounts</h3>
          <button onClick={refresh} disabled={loading || busy !== ''} className="text-[12px] text-muted hover:text-white disabled:opacity-40">Refresh</button>
        </div>
        {loading ? (
          <p className="text-[13px] text-muted">Loading accounts…</p>
        ) : users.length === 0 ? (
          <p className="text-[13px] text-muted">No accounts found.</p>
        ) : (
          <div className="flex flex-col gap-3">
            {users.map(user => (
              <article key={user.id} className="rounded-xl border border-ui-border bg-surface/60 p-4">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div>
                    <div className="text-[14px] font-semibold text-white">{user.username}</div>
                    <div className="text-[11px] text-muted mt-1">{user.role} · {user.provisioning_state || 'uninitialized'} · {user.enabled ? 'enabled' : 'disabled'}</div>
                  </div>
                  {user.role !== 'admin' && (
                    <button onClick={() => handleEnabled(user)} disabled={busy !== ''} className="text-[12px] border border-ui-border rounded-full px-3 py-1.5 text-muted hover:text-white disabled:opacity-40">
                      {busy === user.id ? 'Saving…' : user.enabled ? 'Deactivate' : 'Reactivate'}
                    </button>
                  )}
                </div>
                {user.role !== 'admin' && user.enabled && (!user.provisioning_state || user.provisioning_state === 'uninitialized' || user.provisioning_state === 'failed_recoverable') && (
                  <div className="mt-4">
                    <button onClick={() => handleProvision(user)} disabled={busy !== ''} className="rounded-full bg-accent text-black px-4 py-2 text-[11px] font-bold uppercase tracking-wider disabled:opacity-40">
                      {busy === user.id ? 'Provisioning…' : 'Provision private environment'}
                    </button>
                  </div>
                )}
                {user.provisioning_state === 'awaiting_music_root' && <p className="text-[11px] text-muted mt-3">Private environment is ready. Waiting for the user to select their own approved music folder.</p>}
                {user.provisioning_state === 'ready' && <p className="text-[11px] text-accent mt-3">Private environment ready. The user can now complete their advanced setup.</p>}
              </article>
            ))}
          </div>
        )}
      </div>
    </section>
  )
}
