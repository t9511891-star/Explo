import { useState } from 'react'
import { scanMusicFolderRepair, applyMusicFolderRepair, musicFolderRepairArtworkURL } from '../lib/api'

export default function FolderStructureRepair() {
  const [folderRepairOpen, setFolderRepairOpen] = useState(false)
  const [folderRepairBusy, setFolderRepairBusy] = useState(false)
  const [folderRepairPlan, setFolderRepairPlan] = useState(null)
  const [folderRepairSelected, setFolderRepairSelected] = useState([])
  const [folderRepairIgnoredConflicts, setFolderRepairIgnoredConflicts] = useState([])
  const [folderRepairError, setFolderRepairError] = useState('')
  const [staleAlbumOwnerConfirmation, setStaleAlbumOwnerConfirmation] = useState(null)

  const scanFolderRepair = async () => {
    setFolderRepairBusy(true)
    setFolderRepairError('')
    setFolderRepairPlan(null)
    setFolderRepairSelected([])
    setFolderRepairIgnoredConflicts([])
    setStaleAlbumOwnerConfirmation(null)
    try {
      const plan = await scanMusicFolderRepair()
      setFolderRepairPlan(plan)
      setFolderRepairSelected((plan.operations || []).map(operation => operation.id))
    } catch (err) {
      setFolderRepairError(err.message || 'Could not scan folder structure')
    } finally { setFolderRepairBusy(false) }
  }

  const applyFolderRepair = async (confirmStaleAlbumOwnerReconciliation = false) => {
    if (!folderRepairPlan?.id || !folderRepairSelected.length || folderRepairBusy) return
    setFolderRepairBusy(true)
    setFolderRepairError('')
    try {
      const result = await applyMusicFolderRepair(folderRepairPlan.id, folderRepairSelected, confirmStaleAlbumOwnerReconciliation)
      if (result?.requiresStaleAlbumOwnerReconciliationConfirmation) {
        setStaleAlbumOwnerConfirmation(result.staleAlbumOwner || null)
        setFolderRepairError(result.message || 'An obsolete catalogue folder owner needs explicit confirmation before the selected move can proceed.')
        return
      }
      setStaleAlbumOwnerConfirmation(null)
      const plan = await scanMusicFolderRepair()
      setFolderRepairPlan(plan)
      setFolderRepairSelected((plan.operations || []).map(operation => operation.id))
    } catch (err) {
      setFolderRepairError(err.message || 'Could not apply selected folder repairs')
    } finally { setFolderRepairBusy(false) }
  }


  return <>
    <section className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-white/10 bg-white/[0.025] px-4 py-3">
      <div><div className="text-sm font-medium text-white/85">Folder Structure Repair</div><p className="mt-1 text-xs text-white/45">Read-only scan; review and select each proposed folder operation.</p></div>
      <button type="button" onClick={() => { setFolderRepairOpen(true); scanFolderRepair() }} className="rounded-lg border border-white/15 px-3 py-2 text-xs text-white/75 hover:bg-white/[0.06]">Review folder structure</button>
    </section>
    {folderRepairOpen && <div className="fixed inset-0 z-[60] flex items-center justify-center bg-black/75 p-4" onMouseDown={event => { if (event.target === event.currentTarget && !folderRepairBusy) setFolderRepairOpen(false) }}>
      <section role="dialog" aria-modal="true" aria-labelledby="folder-repair-title" className="max-h-[85vh] w-full max-w-3xl overflow-y-auto rounded-2xl border border-white/15 bg-[#111817] shadow-2xl">
        <header className="sticky top-0 flex items-center justify-between gap-4 border-b border-white/10 bg-[#111817] px-5 py-4">
          <div><h2 id="folder-repair-title" className="text-lg font-semibold text-white">Folder Structure Repair</h2><p className="mt-1 text-xs text-white/45">The scan is read-only. Only checked operations are applied.</p></div>
          <button type="button" onClick={() => setFolderRepairOpen(false)} disabled={folderRepairBusy} className="rounded-lg px-3 py-1.5 text-white/60 hover:bg-white/10">✕</button>
        </header>
        <div className="space-y-4 p-5">
          {folderRepairError && <p role="alert" className="rounded-lg border border-red-300/20 bg-red-300/10 p-3 text-xs text-red-100">{folderRepairError}</p>}
          {staleAlbumOwnerConfirmation && <div className="space-y-2 rounded-lg border border-amber-300/30 bg-amber-300/[0.05] p-3">
            <div className="text-xs font-semibold text-amber-100">Confirm stale catalogue folder reconciliation</div>
            <p className="text-xs text-white/70">The destination folder is physically absent and the old catalogue album has no live tracks. Explo will retain the old album row as a missing tombstone, preserving its history and relationships, then retry the selected folder move. No media file will be deleted or overwritten.</p>
            <div className="break-all text-[11px] text-white/55">Old catalogue path: {staleAlbumOwnerConfirmation.relativePath || 'Unavailable'}</div>
            <div className="break-all text-[11px] text-white/55">Retained as: {staleAlbumOwnerConfirmation.proposedTombstonePath || 'Unavailable'} · Album ID: {staleAlbumOwnerConfirmation.albumId ?? '—'}</div>
            <div className="flex flex-wrap gap-2"><button type="button" onClick={() => applyFolderRepair(true)} disabled={folderRepairBusy || !staleAlbumOwnerConfirmation.albumId} className="rounded-lg border border-amber-200/30 bg-amber-300/10 px-3 py-2 text-xs font-semibold text-amber-100 disabled:opacity-40">Confirm reconciliation and retry move</button><button type="button" onClick={() => setStaleAlbumOwnerConfirmation(null)} disabled={folderRepairBusy} className="rounded-lg border border-white/15 px-3 py-2 text-xs text-white/65">Cancel</button></div>
          </div>}

          {folderRepairBusy && <p className="text-sm text-white/60">Working…</p>}
          {folderRepairPlan && <>
            <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-white/55"><span>{folderRepairPlan.operations?.length || 0} available operation(s)</span><span>{folderRepairPlan.artwork_conflicts?.length || 0} artwork conflict(s) · {(folderRepairPlan.path_conflicts || []).length} path issue(s)</span></div>
            {(folderRepairPlan.operations || []).length === 0 && !(folderRepairPlan.path_conflicts || []).length && <p className="rounded-lg border border-white/10 p-3 text-sm text-white/60">No folder structure repair operations were found in this scan.</p>}
            {(folderRepairPlan.path_conflicts || []).map((conflict, index) => <div key={conflict.source + ':' + conflict.destination + ':' + index} className="rounded-lg border border-amber-300/20 bg-amber-300/[0.04] p-3"><div className="text-xs font-semibold text-amber-100">{conflict.source?.startsWith('catalogue album ') ? 'File integrity issue — empty album folder' : 'Path collision — manual review required'}</div><div className="mt-1 break-all text-[11px] text-white/65">Source / catalogue entry: {conflict.source}</div><div className="break-all text-[11px] text-white/65">Affected folder: {conflict.destination}</div><p className="mt-1 text-[11px] text-amber-100/70">{conflict.reason}</p></div>)}
            {(folderRepairPlan.operations || []).map(operation => <label key={operation.id} className="flex cursor-pointer gap-3 rounded-lg border border-white/10 bg-white/[0.025] p-3">
              <input type="checkbox" checked={folderRepairSelected.includes(operation.id)} onChange={event => setFolderRepairSelected(current => {
                const alternatives = (folderRepairPlan.operations || []).filter(candidate => candidate.kind === 'replace_artist_artwork' && candidate.id !== operation.id && candidate.source.split('/')[1] === operation.source.split('/')[1]).map(candidate => candidate.id)
                return event.target.checked ? [...current.filter(id => !alternatives.includes(id)), operation.id] : current.filter(id => id !== operation.id)
              })} className="mt-1" />
              <span className="min-w-0 flex-1"><span className="block text-sm text-white">{operation.kind === 'create_artist_mirror' ? 'Create missing non-curated artist folder' : operation.kind === 'remove_empty_folder' ? 'Remove empty album folder' : operation.kind === 'copy_artist_artwork' ? 'Copy missing artist artwork' : operation.kind === 'move_misplaced_track' ? (operation.reason?.startsWith('This track belongs to a MusicBrainz release verified as a Single.') ? 'Move verified Single into artist Singles folder' : 'Move track to its indexed album folder') : operation.kind === 'clear_stale_album_entry' ? 'Clear stale catalogue album entry (folder contains no files)' : operation.kind === 'replace_artist_artwork' ? 'Replace conflicting artist artwork (backup retained)' : operation.kind}</span><span className="mt-1 block break-all text-xs text-white/50">{operation.destination}</span><span className="mt-1 block text-xs text-white/45">{operation.reason}</span>{operation.width > 0 && <span className="mt-1 block text-[11px] text-white/35">Artwork: {operation.width} × {operation.height} pixels</span>}</span>
            </label>)}
            {(folderRepairPlan.artwork_conflicts || []).filter(conflict => !folderRepairIgnoredConflicts.includes(conflict.artist)).map(conflict => <div key={conflict.artist} className="rounded-lg border border-amber-300/20 bg-amber-300/[0.04] p-3">
              <div className="text-sm font-medium text-amber-100">Artwork conflict · {conflict.artist}</div>
              <div className="mt-2 grid gap-3 sm:grid-cols-2">
                <div className="rounded bg-black/20 p-2"><div className="text-white/45">Curated · {conflict.curated_width} × {conflict.curated_height}</div><img src={musicFolderRepairArtworkURL(conflict.curated_path)} alt={'Curated artist artwork for ' + conflict.artist} className="mt-2 max-h-48 w-full rounded object-contain" /><div className="mt-1 break-all text-[10px] text-white/55">{conflict.curated_path}</div></div>
                <div className="rounded bg-black/20 p-2"><div className="text-white/45">Non-curated · {conflict.non_curated_width} × {conflict.non_curated_height}</div><img src={musicFolderRepairArtworkURL(conflict.non_curated_path)} alt={'Non-curated artist artwork for ' + conflict.artist} className="mt-2 max-h-48 w-full rounded object-contain" /><div className="mt-1 break-all text-[10px] text-white/55">{conflict.non_curated_path}</div></div>
              </div>
              <div className="mt-3 flex flex-wrap gap-2">
                <button type="button" onClick={() => {
                  const choice = (folderRepairPlan.operations || []).find(operation => operation.kind === 'replace_artist_artwork' && operation.source === conflict.curated_path && operation.destination === conflict.non_curated_path)
                  if (choice) setFolderRepairSelected(current => [...current.filter(id => !(folderRepairPlan.operations || []).some(candidate => candidate.kind === 'replace_artist_artwork' && candidate.id !== choice.id && candidate.source.split('/')[1] === conflict.artist)), choice.id])
                }} className="rounded-lg border border-violet-300/30 bg-violet-300/10 px-3 py-2 text-[11px] text-violet-100">Use curated artwork in non-curated</button>
                <button type="button" onClick={() => {
                  const choice = (folderRepairPlan.operations || []).find(operation => operation.kind === 'replace_artist_artwork' && operation.source === conflict.non_curated_path && operation.destination === conflict.curated_path)
                  if (choice) setFolderRepairSelected(current => [...current.filter(id => !(folderRepairPlan.operations || []).some(candidate => candidate.kind === 'replace_artist_artwork' && candidate.id !== choice.id && candidate.source.split('/')[1] === conflict.artist)), choice.id])
                }} className="rounded-lg border border-violet-300/30 bg-violet-300/10 px-3 py-2 text-[11px] text-violet-100">Use non-curated artwork in curated</button>
                <button type="button" onClick={() => { setFolderRepairSelected(current => current.filter(id => !(folderRepairPlan.operations || []).some(candidate => candidate.kind === 'replace_artist_artwork' && candidate.source.split('/')[1] === conflict.artist && candidate.id === id))); setFolderRepairIgnoredConflicts(current => [...current, conflict.artist]) }} className="rounded-lg border border-white/15 px-3 py-2 text-[11px] text-white/65 hover:bg-white/[0.06]">Ignore this review</button>
              </div>
            </div>)}
          </>}
          <div className="flex flex-wrap justify-between gap-2 border-t border-white/10 pt-4">
            <button type="button" onClick={scanFolderRepair} disabled={folderRepairBusy} className="rounded-lg border border-white/15 px-3 py-2 text-xs text-white/70 hover:bg-white/[0.06] disabled:opacity-50">Rescan</button>
            <button type="button" onClick={applyFolderRepair} disabled={folderRepairBusy || !folderRepairPlan || !folderRepairSelected.length} className="rounded-lg border border-emerald-300/30 bg-emerald-300/10 px-4 py-2 text-xs font-medium text-emerald-100 hover:bg-emerald-300/15 disabled:opacity-40">Apply selected repairs ({folderRepairSelected.length})</button>
          </div>
        </div>
      </section>
    </div>}
  </>
}
