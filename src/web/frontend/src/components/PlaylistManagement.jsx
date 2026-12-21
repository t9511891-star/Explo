import { useCallback, useEffect, useState } from 'react'
import { createNavidromePlaylist, deleteNavidromePlaylist, fetchNavidromePlaylist, fetchNavidromePlaylists, searchNavidromeLibrary, updateNavidromePlaylist } from '../lib/api'

const inputClass = 'w-full rounded-lg border border-white/15 bg-black/25 px-3 py-2 text-sm text-white outline-none focus:border-white/35'
const actionClass = 'rounded-lg border border-white/15 px-3 py-2 text-xs text-white/75 transition hover:bg-white/10 disabled:cursor-not-allowed disabled:opacity-40'

function EmbeddedArtwork({ src, fallbackSrc }) {
  const [currentSrc, setCurrentSrc] = useState(src || fallbackSrc || '')
  useEffect(() => { setCurrentSrc(src || fallbackSrc || '') }, [src, fallbackSrc])
  if (!currentSrc) return <span aria-label="Embedded artwork unavailable" className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border border-white/10 bg-white/[0.04] text-[8px] text-white/40">No cover</span>
  const handleError = () => {
    if (fallbackSrc && currentSrc !== fallbackSrc) setCurrentSrc(fallbackSrc)
    else setCurrentSrc('')
  }
  return <img src={currentSrc} alt="Track cover artwork" loading="lazy" onError={handleError} className="h-10 w-10 shrink-0 rounded-lg bg-white/[0.06] object-cover" />
}

function formatDuration(seconds) {
  const value = Number(seconds) || 0
  return value ? `${Math.floor(value / 60)}:${String(value % 60).padStart(2, '0')}` : '—'
}

export default function PlaylistManagement() {
  const [playlists, setPlaylists] = useState([])
  const [account, setAccount] = useState('')
  const [selectedId, setSelectedId] = useState('')
  const [detail, setDetail] = useState(null)
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [newName, setNewName] = useState('')
  const [name, setName] = useState('')
  const [comment, setComment] = useState('')
  const [isPublic, setIsPublic] = useState(false)
  const [search, setSearch] = useState('')
  const [results, setResults] = useState([])
  const [searching, setSearching] = useState(false)
  const [selectedSongs, setSelectedSongs] = useState([])
  const [deleteConfirm, setDeleteConfirm] = useState(false)

  const loadList = useCallback(async (preferredId = '') => {
    setLoading(true); setError('')
    try {
      const response = await fetchNavidromePlaylists()
      const items = response.playlists || []
      setPlaylists(items); setAccount(response.account || '')
      const nextId = preferredId || (items.some(item => item.id === selectedId) ? selectedId : items[0]?.id || '')
      setSelectedId(nextId)
    } catch (err) { setError(err.message || 'Could not load Navidrome playlists.') }
    finally { setLoading(false) }
  }, [selectedId])

  const loadDetail = useCallback(async id => {
    if (!id) { setDetail(null); return }
    try { const item = await fetchNavidromePlaylist(id); setDetail(item); setName(item.name || ''); setComment(item.comment || ''); setIsPublic(!!item.public) }
    catch (err) { setDetail(null); setError(err.message || 'Could not load playlist.') }
  }, [])

  useEffect(() => { loadList() }, [loadList])
  useEffect(() => { if (selectedId) loadDetail(selectedId); else setDetail(null) }, [selectedId, loadDetail])

  const songs = detail?.entry || []
  const canEdit = !!detail?.can_edit

  async function createPlaylist(event) {
    event.preventDefault(); if (!newName.trim()) return
    setBusy(true); setError(''); setNotice('')
    try { const created = await createNavidromePlaylist(newName.trim()); setNewName(''); await loadList(created.id); setNotice('Playlist created in Navidrome.') }
    catch (err) { setError(err.message || 'Could not create playlist.') } finally { setBusy(false) }
  }

  async function runSearch(event) {
    event.preventDefault(); if (!search.trim()) return
    setSearching(true); setError(''); setSelectedSongs([])
    try { const response = await searchNavidromeLibrary(search.trim()); setResults(response.results || []) }
    catch (err) { setError(err.message || 'Navidrome search failed.') } finally { setSearching(false) }
  }

  async function addSelectedSongs() {
    if (!selectedSongs.length || !detail) return
    setBusy(true); setError(''); setNotice('')
    try { const updated = await updateNavidromePlaylist(selectedId, { add_song_ids: selectedSongs }); setDetail(updated); setSelectedSongs([]); setResults([]); setSearch(''); setNotice('Tracks added to Navidrome playlist.') ; await loadList(selectedId) }
    catch (err) { setError(err.message || 'Could not add tracks.') } finally { setBusy(false) }
  }

  async function removeSong(index) {
    if (!detail || !canEdit) return
    setBusy(true); setError(''); setNotice('')
    try { const updated = await updateNavidromePlaylist(selectedId, { remove_indexes: [index] }); setDetail(updated); setNotice('Track removed.') ; await loadList(selectedId) }
    catch (err) { setError(err.message || 'Could not remove track.') } finally { setBusy(false) }
  }

  async function moveSong(index, direction) {
    const nextIndex = index + direction
    if (!detail || !canEdit || nextIndex < 0 || nextIndex >= songs.length) return
    const reordered = [...songs]
    ;[reordered[index], reordered[nextIndex]] = [reordered[nextIndex], reordered[index]]
    setBusy(true); setError(''); setNotice('')
    try { const updated = await updateNavidromePlaylist(selectedId, { remove_indexes: songs.map((_, i) => i), add_song_ids: reordered.map(song => song.id) }); setDetail(updated); setNotice('Playlist order updated in Navidrome.'); await loadList(selectedId) }
    catch (err) { setError(err.message || 'Could not reorder tracks.') } finally { setBusy(false) }
  }

  async function saveMetadata(event) {
    event.preventDefault(); if (!detail || !canEdit) return
    setBusy(true); setError(''); setNotice('')
    try { const updated = await updateNavidromePlaylist(selectedId, { name: name.trim(), comment, public: isPublic }); setDetail(updated); setNotice('Playlist details saved.') ; await loadList(selectedId) }
    catch (err) { setError(err.message || 'Could not save playlist details.') } finally { setBusy(false) }
  }

  async function removePlaylist() {
    if (!detail || !canEdit) return
    setBusy(true); setError('')
    try { await deleteNavidromePlaylist(selectedId); setDeleteConfirm(false); setDetail(null); setNotice('Playlist deleted from Navidrome.'); await loadList('') }
    catch (err) { setError(err.message || 'Could not delete playlist.') } finally { setBusy(false) }
  }

  return <section className='mt-5 space-y-4'>
    <div className='flex flex-wrap items-start justify-between gap-3'>
      <div><h2 className='text-lg font-semibold text-white'>Navidrome playlists</h2><p className='mt-1 text-xs text-white/45'>Changes are stored in Navidrome and appear in Navis and other Subsonic clients{account ? ` · signed in as ${account}` : ''}.</p></div>
      <button type='button' onClick={() => loadList(selectedId)} disabled={loading} className={actionClass}>Refresh</button>
    </div>
    {error && <p role='alert' className='rounded-lg border border-red-300/25 bg-red-300/10 px-3 py-2 text-xs text-red-100'>{error}</p>}
    {notice && <p role='status' className='rounded-lg border border-emerald-300/20 bg-emerald-300/10 px-3 py-2 text-xs text-emerald-100'>{notice}</p>}
    <form onSubmit={createPlaylist} className='flex flex-wrap gap-2 rounded-xl border border-white/10 bg-black/15 p-3'>
      <input aria-label='New playlist name' value={newName} onChange={event => setNewName(event.target.value)} placeholder='New playlist name' maxLength={120} className={`${inputClass} min-w-[180px] flex-1`} />
      <button type='submit' disabled={busy || !newName.trim()} className={actionClass}>Create playlist</button>
    </form>
    <div className='grid gap-4 lg:grid-cols-[minmax(220px,0.8fr)_minmax(0,1.8fr)]'>
      <aside className='min-w-0 overflow-hidden rounded-xl border border-white/10 bg-black/15'>
        <div className='border-b border-white/10 px-3 py-3 text-xs font-semibold uppercase tracking-wider text-white/45'>Playlists · {playlists.length}</div>
        {loading ? <p className='p-4 text-xs text-white/45'>Loading playlists…</p> : playlists.length ? <div className='max-h-[65vh] overflow-y-auto'>
          {playlists.map(item => <button key={item.id} type='button' onClick={() => { setSelectedId(item.id); setError(''); setNotice('') }} className={`flex w-full items-center justify-between gap-2 border-b border-white/[0.06] px-3 py-3 text-left transition hover:bg-white/[0.05] ${selectedId === item.id ? 'bg-white/[0.08]' : ''}`}>
            <span className='min-w-0'><span className='block truncate text-sm text-white/85'>{item.name}</span><span className='mt-1 block text-[11px] text-white/40'>{item.songCount} tracks · {item.owner || 'Unknown owner'}</span></span>
            <span className='shrink-0 text-[10px] text-white/40'>{item.can_edit ? 'Editable' : 'Read-only'}</span>
          </button>)}
        </div> : <p className='p-4 text-xs text-white/45'>No playlists are visible to this account.</p>}
      </aside>
      <div className='min-w-0 space-y-4'>
        {!detail ? <div className='rounded-xl border border-dashed border-white/15 p-8 text-center text-sm text-white/40'>Select a playlist or create a new one.</div> : <>
          <div className='rounded-xl border border-white/10 bg-black/15 p-4'>
            <div className='flex flex-wrap items-center justify-between gap-2'><div><h3 className='text-base font-semibold text-white'>{detail.name}</h3><p className='mt-1 text-xs text-white/45'>{songs.length} tracks · {detail.owner || 'Unknown owner'} · {detail.public ? 'Public' : 'Private'}</p></div><span className={`rounded-full border px-2.5 py-1 text-[10px] ${canEdit ? 'border-emerald-300/25 text-emerald-100/80' : 'border-white/15 text-white/45'}`}>{canEdit ? 'You can edit' : 'Read-only'}</span></div>
            {!canEdit && <p className='mt-3 text-xs text-white/45'>This playlist belongs to another account or is marked read-only by Navidrome. You can view it, but cannot change it here.</p>}
          </div>
          {canEdit && <form onSubmit={saveMetadata} className='space-y-3 rounded-xl border border-white/10 bg-black/15 p-4'>
            <h4 className='text-xs font-semibold uppercase tracking-wider text-white/45'>Playlist details</h4>
            <label className='block text-xs text-white/55'>Name<input value={name} onChange={event => setName(event.target.value)} maxLength={120} className={`${inputClass} mt-1`} /></label>
            <label className='block text-xs text-white/55'>Description<textarea value={comment} onChange={event => setComment(event.target.value)} rows={2} maxLength={1000} className={`${inputClass} mt-1 resize-y`} /></label>
            <label className='flex items-center gap-2 text-xs text-white/65'><input type='checkbox' checked={isPublic} onChange={event => setIsPublic(event.target.checked)} /> Public playlist</label>
            <div className='flex flex-wrap gap-2'><button type='submit' disabled={busy || !name.trim()} className={actionClass}>Save details</button><button type='button' onClick={() => setDeleteConfirm(true)} disabled={busy} className='rounded-lg border border-red-300/25 px-3 py-2 text-xs text-red-100/80 hover:bg-red-300/10 disabled:opacity-40'>Delete playlist</button></div>
          </form>}
          <div className='overflow-hidden rounded-xl border border-white/10 bg-black/15'>
            <div className='border-b border-white/10 px-4 py-3 text-xs font-semibold uppercase tracking-wider text-white/45'>Tracks · order as stored in Navidrome</div>
            {songs.length ? songs.map((song,index) => <div key={`${song.id}-${index}`} className='flex items-center gap-3 border-b border-white/[0.06] px-3 py-2.5 last:border-0'><span className='w-6 shrink-0 text-right text-[11px] text-white/30'>{index+1}</span><EmbeddedArtwork src={song.artwork_url} fallbackSrc={song.fallback_artwork_url} /><span className='min-w-0 flex-1'><span className='block truncate text-sm text-white/85'>{song.title}</span><span className='mt-0.5 block truncate text-[11px] text-white/40'>{song.artist}{song.album ? ` · ${song.album}` : ''}</span></span><span className='shrink-0 text-[11px] text-white/35'>{formatDuration(song.duration)}</span>{canEdit && <div className='flex shrink-0 items-center gap-1'><button type='button' onClick={() => moveSong(index,-1)} disabled={busy || index===0} aria-label={`Move ${song.title} up`} className='rounded-md px-1.5 py-1 text-xs text-white/45 hover:bg-white/10 disabled:opacity-20'>↑</button><button type='button' onClick={() => moveSong(index,1)} disabled={busy || index===songs.length-1} aria-label={`Move ${song.title} down`} className='rounded-md px-1.5 py-1 text-xs text-white/45 hover:bg-white/10 disabled:opacity-20'>↓</button><button type='button' onClick={() => removeSong(index)} disabled={busy} aria-label={`Remove ${song.title}`} className='rounded-md px-2 py-1 text-xs text-white/45 hover:bg-red-300/10 hover:text-red-100 disabled:opacity-40'>Remove</button></div>}</div>) : <p className='p-4 text-xs text-white/40'>This playlist is empty.</p>}
          </div>
          {canEdit && <div className='space-y-3 rounded-xl border border-white/10 bg-black/15 p-4'>
            <h4 className='text-xs font-semibold uppercase tracking-wider text-white/45'>Add tracks from your Navidrome library</h4>
            <form onSubmit={runSearch} className='flex gap-2'><input value={search} onChange={event => setSearch(event.target.value)} placeholder='Search title, artist or album' className={`${inputClass} min-w-0 flex-1`} /><button type='submit' disabled={searching || !search.trim()} className={actionClass}>{searching ? 'Searching…' : 'Search'}</button></form>
            {results.length > 0 && <div className='max-h-64 space-y-1 overflow-y-auto rounded-lg border border-white/10 p-2'>{results.map(song => <label key={song.id} className='flex cursor-pointer items-start gap-2 rounded-md px-2 py-2 hover:bg-white/[0.04]'><input type='checkbox' checked={selectedSongs.includes(song.id)} onChange={event => setSelectedSongs(current => event.target.checked ? [...current,song.id] : current.filter(id => id !== song.id))} className='mt-1' /><EmbeddedArtwork src={song.artwork_url} fallbackSrc={song.fallback_artwork_url} /><span className='min-w-0 flex-1'><span className='block truncate text-xs text-white/85'>{song.title}</span><span className='mt-0.5 block truncate text-[10px] text-white/40'>{song.artist}{song.album ? ` · ${song.album}` : ''}</span></span><span className='text-[10px] text-white/35'>{formatDuration(song.duration)}</span></label>)}</div>}
            {results.length > 0 && <button type='button' onClick={addSelectedSongs} disabled={busy || !selectedSongs.length} className={actionClass}>Add selected tracks ({selectedSongs.length})</button>}
          </div>}
        </>}
      </div>
    </div>
    {deleteConfirm && <div className='fixed inset-0 z-[100] flex items-center justify-center bg-black/80 p-4'><section role='alertdialog' aria-modal='true' className='w-full max-w-md rounded-xl border border-red-300/25 bg-[#151817] p-5'><h3 className='text-base font-semibold text-white'>Delete this playlist?</h3><p className='mt-2 text-sm text-white/55'>This deletes the playlist from Navidrome. It will also disappear from Navis and other Subsonic clients. The music files are not affected.</p><div className='mt-4 flex justify-end gap-2'><button type='button' onClick={() => setDeleteConfirm(false)} disabled={busy} className={actionClass}>Cancel</button><button type='button' onClick={removePlaylist} disabled={busy} className='rounded-lg border border-red-300/30 bg-red-500/20 px-3 py-2 text-xs text-red-100 disabled:opacity-40'>{busy ? 'Deleting…' : 'Delete playlist'}</button></div></section></div>}
  </section>
}
