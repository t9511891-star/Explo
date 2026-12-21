import { useCallback, useEffect, useMemo, useState } from 'react'
import { fetchAlbumRepairCandidates, previewManualTrackMetadataRepair, applyTrackMetadataRepairBatch, acceptTrackMetadataRepair, restoreTrackMetadataRepair } from '../lib/api'

const PAGE_SIZE = 100

export default function AlbumRepair() {
  const [rows, setRows] = useState([])
  const [total, setTotal] = useState(0)
  const [offset, setOffset] = useState(0)
  const [search, setSearch] = useState('')
  const [selected, setSelected] = useState({})
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const [proposals, setProposals] = useState([])
  const [appliedIds, setAppliedIds] = useState([])
  const selectedRows = useMemo(() => rows.filter(row => selected[row.trackId]), [rows, selected])

  const load = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const result = await fetchAlbumRepairCandidates({ limit: PAGE_SIZE, offset, search })
      setRows(result.candidates || [])
      setTotal(Number(result.total) || 0)
      setSelected({})
    } catch (err) {
      setError(err.message || 'Could not load Album Repair candidates')
      setRows([])
      setTotal(0)
    } finally { setLoading(false) }
  }, [offset, search])

  useEffect(() => { load() }, [load])

  const toggle = id => setSelected(current => ({ ...current, [id]: !current[id] }))
  const togglePage = checked => {
    const next = {}
    if (checked) rows.forEach(row => { if (!row.albumMusicBrainzReleaseId && !row.trackMusicBrainzAlbumId) next[row.trackId] = true })
    setSelected(next)
  }

  const previewSelected = async () => {
    if (!selectedRows.length || busy) return
    setBusy(true)
    setError('')
    setMessage('Preparing metadata-only previews for the explicitly selected tracks…')
    setProposals([])
    setAppliedIds([])
    const prepared = []
    const failures = []
    for (const row of selectedRows) {
      if (!row.mainArtist) {
        failures.push(row.title + ': no primary artist is available; review the artist credit first.')
        continue
      }
      try {
        const proposal = await previewManualTrackMetadataRepair(row.relativePath, {
          album: 'Single',
          album_artist: row.mainArtist,
          album_artist_credit: row.mainArtist,
          musicbrainz_album_id: '',
          musicbrainz_release_group_id: '',
          musicbrainz_album_artist_id: '',
        })
        prepared.push({ trackId: row.trackId, title: row.title, path: row.relativePath, proposal })
      } catch (err) {
        failures.push(row.title + ' (' + row.relativePath + '): ' + (err.message || 'preview failed'))
      }
    }
    setProposals(prepared)
    if (failures.length) {
      setError(failures.join('\n'))
      setMessage('Preview incomplete. Nothing has been applied. Correct the listed issues and preview the complete selection again.')
    } else {
      setMessage('Preview ready for ' + prepared.length + ' selected track(s). Review the exact changes before applying.')
    }
    setBusy(false)
  }

  const applySelected = async () => {
    if (busy || !proposals.length || proposals.length !== selectedRows.length) return
    setBusy(true)
    setError('')
    try {
      const result = await applyTrackMetadataRepairBatch(proposals.map(item => item.proposal.id))
      const ids = (result.applied || []).map(item => item.id)
      if (ids.length !== proposals.length) throw new Error('The server did not confirm every selected proposal. Keep the repair state open and inspect the proposal statuses before proceeding.')
      setAppliedIds(ids)
      setMessage('All selected single tags were applied with backups. No files or folders were moved. Choose Keep changes or Restore changes.')
      await load()
    } catch (err) {
      setError(err.message || 'Could not apply the selected single classifications')
      setMessage('The batch did not complete successfully. Check the recovery state before retrying.')
    } finally { setBusy(false) }
  }

  const finalize = async keep => {
    if (busy || !appliedIds.length) return
    setBusy(true)
    setError('')
    const failures = []
    for (const id of appliedIds) {
      try {
        if (keep) await acceptTrackMetadataRepair(id)
        else await restoreTrackMetadataRepair(id)
      } catch (err) { failures.push(id + ': ' + (err.message || 'operation failed')) }
    }
    if (failures.length) {
      setError(failures.join('\n'))
      setMessage('Some proposal backups remain unresolved. Do not start another repair until these statuses are reconciled.')
    } else {
      setMessage(keep ? 'The selected single classifications were kept. Run Folder Integrity separately to review physical folder moves.' : 'The selected single classifications were restored.')
      setAppliedIds([])
      setProposals([])
      await load()
    }
    setBusy(false)
  }

  return <section className="space-y-4 rounded-xl border border-white/10 bg-[#111] p-4">
    <div>
      <h2 className="text-lg font-semibold text-white">Album Repair</h2>
      <p className="mt-1 text-sm text-white/55">Review tracks individually before classifying selected tracks as singles. Tracks carrying a MusicBrainz release ID are held back until release verification is implemented. This workflow changes embedded metadata only; Folder Integrity remains responsible for moving files.</p>
    </div>
    <div className="flex flex-wrap items-center gap-2">
      <input value={search} onChange={event => { setOffset(0); setSearch(event.target.value) }} placeholder="Filter title, artist, album or path" className="min-w-[220px] flex-1 rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-sm text-white" />
      <button type="button" onClick={load} disabled={loading || busy} className="rounded-lg border border-white/15 px-3 py-2 text-sm text-white disabled:opacity-40">Refresh</button>
    </div>
    <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-white/55">
      <span>{total} candidate track(s) · {selectedRows.length} selected on this page</span>
      <label className="flex items-center gap-2"><input type="checkbox" checked={rows.length > 0 && rows.every(row => !!selected[row.trackId])} onChange={event => togglePage(event.target.checked)} /> Select this page</label>
    </div>
    {loading ? <p className="py-8 text-center text-sm text-white/50">Loading candidates…</p> : rows.length === 0 ? <p className="py-8 text-center text-sm text-white/50">No candidate tracks found.</p> : <div className="overflow-x-auto rounded-lg border border-white/10">
      <table className="w-full min-w-[760px] text-left text-xs">
        <thead className="bg-white/[0.04] text-white/50"><tr><th className="p-3">Select</th><th className="p-3">Track / artist credits</th><th className="p-3">Current album</th><th className="p-3">Release identity</th><th className="p-3">Partition / path</th></tr></thead>
        <tbody>{rows.map(row => <tr key={row.trackId} className="border-t border-white/[0.07] align-top">
          <td className="p-3"><input type="checkbox" checked={!!selected[row.trackId]} disabled={!!(row.albumMusicBrainzReleaseId || row.trackMusicBrainzAlbumId)} onChange={() => toggle(row.trackId)} aria-label={'Select ' + row.title} /></td>
          <td className="p-3"><div className="font-medium text-white">{row.title}</div><div className="mt-1 text-white/65">{row.artistCredit || row.mainArtist || 'Unknown artist'}</div><div className="mt-1 text-white/40">Primary: {row.mainArtist || 'Unavailable'}</div></td>
          <td className="p-3"><div className="text-white/80">{row.album || 'No album tag'}</div><div className="mt-1 text-white/40">Album artist: {row.albumArtistCredit || 'Not set'}</div></td>
          <td className="p-3">{row.albumMusicBrainzReleaseId || row.trackMusicBrainzAlbumId ? <div className="text-amber-200">Release ID needs verification first</div> : <div className="text-white/60">No release ID present</div>}<div className="mt-1 break-all text-white/40">{row.albumMusicBrainzReleaseId || row.trackMusicBrainzAlbumId || '—'}</div></td>
          <td className="p-3"><div className="text-white/60">{row.curated ? 'Curated' : 'Non-curated'}</div><div className="mt-1 break-all text-white/40">{row.relativePath}</div></td>
        </tr>)}</tbody>
      </table>
    </div>}
    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="flex gap-2">
        <button type="button" onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))} disabled={offset === 0 || loading || busy} className="rounded-lg border border-white/10 px-3 py-2 text-xs text-white disabled:opacity-30">Previous</button>
        <button type="button" onClick={() => setOffset(offset + PAGE_SIZE)} disabled={offset + PAGE_SIZE >= total || loading || busy} className="rounded-lg border border-white/10 px-3 py-2 text-xs text-white disabled:opacity-30">Next</button>
      </div>
      <button type="button" onClick={previewSelected} disabled={!selectedRows.length || busy || appliedIds.length > 0} className="rounded-lg bg-white px-4 py-2 text-sm font-semibold text-black disabled:opacity-35">{busy ? 'Working…' : 'Preview selected as Singles'}</button>
    </div>
    {message && <p className="rounded-lg border border-white/10 bg-white/[0.03] p-3 text-sm text-white/75">{message}</p>}
    {error && <pre className="max-h-48 overflow-auto whitespace-pre-wrap rounded-lg border border-red-400/20 bg-red-500/5 p-3 text-xs text-red-200">{error}</pre>}
    {proposals.length > 0 && appliedIds.length === 0 && <div className="space-y-3 rounded-lg border border-white/10 p-3">
      <h3 className="text-sm font-semibold text-white">Preview · {proposals.length} selected track(s)</h3>
      {proposals.map(item => <div key={item.trackId} className="border-b border-white/[0.07] pb-2 last:border-0"><div className="text-sm text-white">{item.title}</div><div className="mt-1 text-xs text-white/45">{item.path}</div><div className="mt-1 text-xs text-white/65">{(item.proposal.changes || []).map(change => change.field + ': ' + (change.current || '(empty)') + ' → ' + (change.proposed || '(empty)')).join(' · ')}</div></div>)}
      <button type="button" onClick={applySelected} disabled={busy || proposals.length !== selectedRows.length} className="rounded-lg bg-emerald-500 px-4 py-2 text-sm font-semibold text-black disabled:opacity-40">Apply all reviewed metadata changes</button>
    </div>}
    {appliedIds.length > 0 && <div className="flex flex-wrap gap-2 rounded-lg border border-amber-300/20 bg-amber-300/[0.04] p-3">
      <button type="button" onClick={() => finalize(true)} disabled={busy} className="rounded-lg bg-white px-4 py-2 text-sm font-semibold text-black disabled:opacity-40">Keep changes</button>
      <button type="button" onClick={() => finalize(false)} disabled={busy} className="rounded-lg border border-white/20 px-4 py-2 text-sm text-white disabled:opacity-40">Restore changes</button>
    </div>}
  </section>
}
