import { useEffect, useState } from 'react'
import { fetchAllowedMusicRoots } from '../lib/api'
import AdminUsers from './AdminUsers'

export default function AdminDashboard({ onLogout }) {
  const [roots, setRoots] = useState([])
  const [loadingRoots, setLoadingRoots] = useState(true)
  const [rootError, setRootError] = useState('')

  useEffect(() => {
    fetchAllowedMusicRoots()
      .then(data => setRoots(data.allowed_roots || []))
      .catch(err => setRootError(err.message || 'Could not load server storage configuration.'))
      .finally(() => setLoadingRoots(false))
  }, [])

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
          <p className="text-[13px] text-muted mt-2">This account manages the Explo server. It has no personal music library, catalogue database, discovery profile or integration credentials.</p>
          <div className="rounded-xl border border-ui-border bg-surface/70 p-4 mt-6">
            <h2 className="text-[14px] font-semibold">Approved music storage roots</h2>
            <p className="text-[12px] text-muted mt-1">These locations are configured by the server operator. Users can select only their own dedicated subfolder within an approved location.</p>
            {loadingRoots ? <p className="text-[12px] text-muted mt-3">Loading server configuration…</p> :
              rootError ? <p className="text-[12px] text-danger mt-3">{rootError}</p> :
              roots.length ? <ul className="mt-3 space-y-2">{roots.map(root => <li key={root} className="text-[12px] break-all">{root}</li>)}</ul> :
              <p className="text-[12px] text-danger mt-3">No approved music roots are available. Check the server deployment configuration.</p>}
          </div>
        </section>
        <AdminUsers />
      </div>
    </div>
  )
}
