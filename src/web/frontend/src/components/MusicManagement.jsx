import { useCallback, useEffect, useState } from 'react'
import { fetchMusicCatalog, fetchMusicCatalogScan, startMusicCatalogScan } from '../lib/api'

const PAGE_SIZE = 50

function formatDuration(milliseconds) {
  if (!milliseconds || milliseconds < 0) return '—'
  const seconds = Math.floor(milliseconds / 1000)
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`
}

function formatGain(value) {
  if (value === undefined || value === null || value === 0) return '—'
  return `${value > 0 ? '+' : ''}${Number(value).toFixed(2)} dB`
}

function buttonClass(active) {
  return `rounded-lg border px-3 py-2 text-sm transition-colors ${active
    ? 'border-white/20 bg-white/15 text-white'
    : 'border-transparent text-white/60 hover:bg-white/5 hover:text-white'}`
}

export default function MusicManagement({ enabled = true }) {
  const [view, setView] = useState('tracks')
  const [scope, setScope] = useState('all')
  const [searchInput, setSearchInput] = useState('')
  const [search, setSearch] = useState('')
  const [offset, setOffset] = useState(0)
  const [data, setData] = useState({ tracks: [], albums: [], artists: [], total: 0, scan: null })
  const [loading, setLoading] = useState(false)
  const [scanLoading, setScanLoading] = useState(false)
  const [error, setError] = useState('')

  const load = useCallback(async () => {
    if (!enabled) return
    setLoading(true)
    try {
      const result = await fetchMusicCatalog({ view, scope, search, limit: PAGE_SIZE, offset })
      setData(current => ({ ...current, ...result }))
      setError('')
    } catch (err) {
      setError(err.message || 'Could not load music library')
    } finally {
      setLoading(false)
    }
  }, [enabled, view, scope, search, offset])

  const refreshScan = useCallback(async () => {
    if (!enabled) return
    try {
      const result = await fetchMusicCatalogScan()
      setData(current => ({ ...current, scan: result.scan }))
    } catch (err) {
      setError(err.message || 'Could not load scan status')
    }
  }, [enabled])

  useEffect(() => {
    load()
  }, [load])

  useEffect(() => {
    const status = data.scan?.status
    if (status !== 'queued' && status !== 'running') return undefined
    const timer = window.setInterval(() => {
      load()
      refreshScan()
    }, 2500)
    return () => window.clearInterval(timer)
  }, [data.scan?.status, load, refreshScan])

  const startScan = async () => {
    setScanLoading(true)
    setError('')
    try {
      await startMusicCatalogScan()
      await refreshScan()
    } catch (err) {
      setError(err.message || 'Could not start library scan')
    } finally {
      setScanLoading(false)
    }
  }

  const submitSearch = event => {
    event.preventDefault()
    setOffset(0)
    setSearch(searchInput.trim())
  }

  const changeView = nextView => {
    setOffset(0)
    setView(nextView)
  }

  const scan = data.scan
  const scanning = scan?.status === 'queued' || scan?.status === 'running'
  const progress = scan?.totalFiles > 0
    ? Math.min(100, Math.round((scan.processedFiles / scan.totalFiles) * 100))
    : 0
  const rows = view === 'albums' ? data.albums : view === 'artists' ? data.artists : data.tracks
  const viewLabel = view === 'albums' ? 'Albums' : view === 'artists' ? 'Artists' : 'Tracks'

  if (!enabled) {
    return (
      <div className="rounded-2xl border border-white/10 bg-white/[0.03] p-8 text-center">
        <span className="mx-auto mb-4 block text-4xl text-white/40">♫</span>
        <h2 className="text-lg font-semibold text-white">Music catalogue unavailable</h2>
        <p className="mt-2 text-sm text-white/60">
          Music Management requires the tenant database catalogue, which is not enabled in this installation mode.
        </p>
      </div>
    )
  }

  return (
    <div className="space-y-6 text-white">
      <div className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
        <div>
          <div className="flex items-center gap-2 text-white/50">
            <span className="text-base">♫</span>
            <span className="text-xs font-medium uppercase tracking-[0.18em]">Your library</span>
          </div>
          <h1 className="mt-2 text-2xl font-semibold">Music Management</h1>
          <p className="mt-1 text-sm text-white/55">
            Browse and organize the music stored in your personal library.
          </p>
        </div>
        <button
          type="button"
          onClick={startScan}
          disabled={scanLoading || scanning}
          className="inline-flex items-center justify-center gap-2 rounded-xl border border-white/15 bg-white/10 px-4 py-2.5 text-sm font-medium text-white transition hover:bg-white/15 disabled:cursor-not-allowed disabled:opacity-50"
        >
          <span className={scanLoading || scanning ? 'animate-spin' : ''}>{scanLoading || scanning ? '↻' : '⌕'}</span>
          {scanning ? 'Scanning library…' : scan?.status === 'completed' ? 'Scan library again' : 'Scan library'}
        </button>
      </div>

      {scan && (
        <div className="rounded-xl border border-white/10 bg-white/[0.035] p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="text-sm font-medium text-white">
              {scanning ? 'Library scan in progress' : scan.status === 'completed' ? 'Last library scan completed' : 'Last library scan failed'}
            </div>
            <div className="text-xs text-white/50">
              {scan.processedFiles.toLocaleString()} / {scan.totalFiles.toLocaleString()} files
            </div>
          </div>
          <div className="mt-3 h-2 overflow-hidden rounded-full bg-white/10">
            <div className="h-full rounded-full bg-sky-400 transition-all" style={{ width: `${progress}%` }} />
          </div>
          {scan.error && <p className="mt-3 text-xs text-amber-200/80">{scan.error}</p>}
        </div>
      )}

      {error && (
        <div className="rounded-xl border border-red-400/20 bg-red-400/10 px-4 py-3 text-sm text-red-100">
          {error}
        </div>
      )}

      <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex flex-wrap gap-1 rounded-xl border border-white/10 bg-black/10 p-1">
          <button type="button" className={buttonClass(view === 'tracks')} onClick={() => changeView('tracks')}>Tracks</button>
          <button type="button" className={buttonClass(view === 'albums')} onClick={() => changeView('albums')}>Albums</button>
          <button type="button" className={buttonClass(view === 'artists')} onClick={() => changeView('artists')}>Artists</button>
        </div>
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center">
          <div className="flex flex-wrap gap-1 rounded-xl border border-white/10 bg-black/10 p-1">
            <button type="button" className={buttonClass(scope === 'all')} onClick={() => { setOffset(0); setScope('all') }}>All music</button>
            <button type="button" className={buttonClass(scope === 'curated')} onClick={() => { setOffset(0); setScope('curated') }}>Curated</button>
            <button type="button" className={buttonClass(scope === 'non-curated')} onClick={() => { setOffset(0); setScope('non-curated') }}>Non-curated</button>
          </div>
          <form onSubmit={submitSearch} className="flex w-full gap-2 sm:w-auto lg:max-w-md">
            <div className="relative min-w-0 flex-1">
              <span className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-white/35">⌕</span>
              <input
                value={searchInput}
                onChange={event => setSearchInput(event.target.value)}
                placeholder={`Search ${viewLabel.toLowerCase()}`}
                className="w-full rounded-xl border border-white/10 bg-black/20 py-2.5 pl-9 pr-3 text-sm text-white outline-none placeholder:text-white/35 focus:border-white/25"
              />
            </div>
            <button type="submit" className="rounded-xl border border-white/10 bg-white/10 px-4 text-sm text-white hover:bg-white/15">
              Search
            </button>
          </form>
        </div>
      </div>

      <div className="overflow-hidden rounded-2xl border border-white/10 bg-black/10">
        <div className="flex items-center justify-between border-b border-white/10 px-4 py-3">
          <div className="flex items-center gap-2 text-sm font-medium">
            <span className="text-white/50">♫</span>
            {viewLabel}
            <span className="text-xs font-normal text-white/40">{data.total.toLocaleString()}</span>
          </div>
          <button type="button" onClick={load} disabled={loading} className="rounded-lg p-2 text-white/50 hover:bg-white/10 hover:text-white disabled:opacity-40" aria-label="Refresh library">
            <span className={loading ? 'animate-spin' : ''}>↻</span>
          </button>
        </div>

        {rows.length === 0 ? (
          <div className="px-6 py-14 text-center">
            <span className="mx-auto mb-3 block text-3xl text-white/25">♫</span>
            <p className="text-sm font-medium text-white/75">
              {loading ? 'Loading your library…' : scanning ? 'Your music is being indexed…' : scan ? `No matching ${viewLabel.toLowerCase()} found` : 'Your library has not been indexed yet'}
            </p>
            <p className="mt-1 text-xs text-white/45">
              {scan ? 'Try another search or scope, or scan the library again.' : 'Start a library scan to populate Music Management.'}
            </p>
          </div>
        ) : view === 'tracks' ? (
          <div className="divide-y divide-white/[0.06]">
            {data.tracks.map(track => (
              <div key={track.id} className="grid grid-cols-1 gap-2 px-4 py-3 transition hover:bg-white/[0.035] sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center">
                <div className="min-w-0">
                  <div className="truncate text-sm font-medium text-white">{track.title}</div>
                  <div className="mt-1 truncate text-xs text-white/55">
                    {track.artistCredit || track.mainArtist || 'Unknown artist'}
                    {track.album ? ` · ${track.album}` : ''}
                  </div>
                  <div className="mt-1 truncate text-[11px] text-white/35">{track.relativePath}</div>
                </div>
                <div className="flex flex-wrap items-center gap-3 text-xs text-white/50 sm:justify-end">
                  <span>{formatDuration(track.durationMs)}</span>
                  <span>{track.bpm ? `${track.bpm} BPM` : 'BPM —'}</span>
                  <span title="Track ReplayGain">Track RG {formatGain(track.replayGainTrackGain)}</span>
                  <span title="Album ReplayGain">Album RG {formatGain(track.replayGainAlbumGain)}</span>
                  <span className={track.curated ? 'text-emerald-300/80' : 'text-white/40'}>
                    {track.curated ? 'Curated' : 'Non-curated'}
                  </span>
                </div>
              </div>
            ))}
          </div>
        ) : view === 'albums' ? (
          <div className="divide-y divide-white/[0.06]">
            {data.albums.map(album => (
              <div key={album.id} className="grid grid-cols-1 gap-2 px-4 py-3 transition hover:bg-white/[0.035] sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center">
                <div className="min-w-0">
                  <div className="truncate text-sm font-medium text-white">{album.title}</div>
                  <div className="mt-1 truncate text-xs text-white/55">
                    {album.artistCredit || album.mainArtist || 'Unknown artist'}
                    {album.releaseYear ? ` · ${album.releaseYear}` : ''}
                  </div>
                  <div className="mt-1 truncate text-[11px] text-white/35">{album.relativePath}</div>
                </div>
                <div className="flex items-center gap-3 text-xs text-white/50 sm:justify-end">
                  <span>{album.trackCount} tracks</span>
                  <span className={album.curated ? 'text-emerald-300/80' : 'text-white/40'}>
                    {album.curated ? 'Curated' : 'Non-curated'}
                  </span>
                </div>
              </div>
            ))}
          </div>
        ) : (
          <div className="divide-y divide-white/[0.06]">
            {data.artists.map(artist => (
              <div key={artist.id} className="flex flex-wrap items-center justify-between gap-2 px-4 py-3 transition hover:bg-white/[0.035]">
                <div className="min-w-0">
                  <div className="truncate text-sm font-medium text-white">{artist.name}</div>
                  {artist.sortName && artist.sortName !== artist.name && (
                    <div className="mt-1 truncate text-xs text-white/40">{artist.sortName}</div>
                  )}
                </div>
                <div className="flex items-center gap-3 text-xs text-white/50">
                  <span>{artist.albumCount} albums</span>
                  <span>{artist.trackCount} tracks</span>
                </div>
              </div>
            ))}
          </div>
        )}

        {data.total > PAGE_SIZE && (
          <div className="flex items-center justify-between border-t border-white/10 px-4 py-3">
            <span className="text-xs text-white/45">
              Showing {offset + 1}–{Math.min(offset + rows.length, data.total)} of {data.total.toLocaleString()}
            </span>
            <div className="flex gap-2">
              <button type="button" onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))} disabled={offset === 0} className="rounded-lg border border-white/10 px-3 py-1.5 text-xs text-white/70 disabled:opacity-30">Previous</button>
              <button type="button" onClick={() => setOffset(offset + PAGE_SIZE)} disabled={offset + PAGE_SIZE >= data.total} className="rounded-lg border border-white/10 px-3 py-1.5 text-xs text-white/70 disabled:opacity-30">Next</button>
            </div>
          </div>
        )}
      </div>
    </div>
  )
}
