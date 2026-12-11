import AdminUsers from './AdminUsers'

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
          <p className="text-[13px] text-muted mt-2">This account manages Explo users and server-wide settings. It has no personal music library, catalogue database, discovery profile or integration credentials.</p>
          <p className="text-[12px] text-muted mt-3">Personal music folders are created automatically from each account username. No user needs to select or enter a filesystem path.</p>
        </section>
        <AdminUsers />
      </div>
    </div>
  )
}
