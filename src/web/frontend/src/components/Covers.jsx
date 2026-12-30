import { Fragment, useCallback, useEffect, useMemo, useState } from 'react'
import { metadataRepairArtworkURL, fetchIndependentCoverCandidates, reviewIndependentCoverRelease, previewIndependentCoverMetadata, applyIndependentCoverMetadata, keepIndependentCoverMetadata, restoreIndependentCoverMetadata, persistIndependentCoverRelation } from '../lib/api'

const PAGE_SIZE = 100
const MBID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

function CoverArtwork({ path }) {
  const [failed, setFailed] = useState(!path)
  if (failed) return <div aria-label="Embedded artwork unavailable" className="flex h-12 w-12 shrink-0 items-center justify-center rounded-lg border border-white/10 bg-white/[0.04] text-[8px] text-white/40">No cover</div>
  return <img src={metadataRepairArtworkURL(path)} alt="Embedded cover artwork" loading="lazy" onError={() => setFailed(true)} className="h-12 w-12 shrink-0 rounded-lg bg-white/[0.06] object-cover" />
}

function fieldError(draft) {
  if (!String(draft.coverArtist || '').trim()) return 'Enter the cover artist name.'
  if (!String(draft.coverTitle || '').trim()) return 'Enter the title that should appear in Navidrome and in the filename.'
  if (!MBID.test(String(draft.recordingId || '').trim())) return 'Enter a valid MusicBrainz recording UUID for the original song.'
  if (!MBID.test(String(draft.releaseId || '').trim())) return 'Enter a valid MusicBrainz release UUID for the original song.'
  return ''
}

export default function Covers() {
  const [candidates, setCandidates] = useState([])
  const [total, setTotal] = useState(0)
  const [offset, setOffset] = useState(0)
  const [search, setSearch] = useState('')
  const [includeVerified, setIncludeVerified] = useState(false)
  const [loading, setLoading] = useState(false)
  const [busyTrack, setBusyTrack] = useState(null)
  const [expandedTrackId, setExpandedTrackId] = useState(null)
  const [drafts, setDrafts] = useState({})
  const [reviews, setReviews] = useState({})
  const [proposals, setProposals] = useState({})
  const [applied, setApplied] = useState({})
  const [pendingRelations, setPendingRelations] = useState({})
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')

  const loadCandidates = useCallback(async ({ preserve = false } = {}) => {
    if (!preserve) setLoading(true)
    setError('')
    try {
      const result = await fetchIndependentCoverCandidates({ search, limit: PAGE_SIZE, offset, includeVerified })
      const next = result.candidates || []
      setCandidates(next)
      setTotal(Number(result.total) || 0)
      setDrafts(current => {
        const updated = { ...current }
        for (const item of next) if (!updated[item.trackId]) updated[item.trackId] = {
          coverArtist: item.mainArtist || item.artistCredit || '',
          coverTitle: item.title || '',
          recordingId: item.originalRecordingId || item.recordingId || '',
          releaseId: item.verifiedReleaseId || item.releaseId || '',
        }
        return updated
      })
    } catch (err) {
      setError(err.message || 'Could not load the Covers queue.')
      if (!preserve) { setCandidates([]); setTotal(0) }
    } finally { if (!preserve) setLoading(false) }
  }, [search, offset, includeVerified])

  useEffect(() => { loadCandidates() }, [loadCandidates])

  const verifiedCount = useMemo(() => candidates.filter(item => item.verification === 'verified').length, [candidates])

  const updateDraft = (trackId, field, value) => {
    setDrafts(current => ({ ...current, [trackId]: { ...(current[trackId] || {}), [field]: value } }))
    if (field === 'recordingId' || field === 'releaseId') setReviews(current => { const next = { ...current }; delete next[trackId]; return next })
  }

  const toggleExpansion = trackId => {
    setExpandedTrackId(current => current === trackId ? null : trackId)
    setError('')
  }

  const reviewOriginalRelease = async item => {
    const draft = drafts[item.trackId] || {}
    const validation = fieldError(draft)
    if (validation) { setError(validation); return }
    setBusyTrack(item.trackId); setError(''); setMessage('Matching the entered recording ID against the selected MusicBrainz release…')
    try {
      const review = await reviewIndependentCoverRelease(item.trackId, draft.recordingId.trim(), draft.releaseId.trim())
      const match = review.tracks?.[0]
      if (!review.coverMode || !review.eligible || !match?.matched || !String(match.recordingId || '').trim().toLowerCase().includes(draft.recordingId.trim().toLowerCase())) {
        throw new Error('The entered recording ID did not produce one unambiguous match in this release with a stable local file snapshot. No file or catalogue data was changed.')
      }
      if (String(match.recordingId || '').toLowerCase() !== draft.recordingId.trim().toLowerCase()) {
        throw new Error('MusicBrainz matched a different recording ID. Check both UUIDs; nothing was changed.')
      }
      setReviews(current => ({ ...current, [item.trackId]: review }))
      setMessage('Original recording matched. Review the original title and artist below before preparing the cover metadata.')
    } catch (err) {
      setReviews(current => { const next = { ...current }; delete next[item.trackId]; return next })
      setError(err.message || 'Could not review the original-song release.')
    } finally { setBusyTrack(null) }
  }

  const prepareCover = async item => {
    const draft = drafts[item.trackId] || {}
    const review = reviews[item.trackId]
    const match = review?.tracks?.[0]
    const validation = fieldError(draft)
    if (validation) { setError(validation); return }
    if (!review?.eligible || !match?.matched || review.releaseId?.toLowerCase() !== draft.releaseId.trim().toLowerCase() || match.recordingId?.toLowerCase() !== draft.recordingId.trim().toLowerCase()) {
      setError('Review the exact recording and release IDs again before preparing cover metadata.')
      return
    }
    if (busyTrack !== null || proposals[item.trackId] || applied[item.trackId]) return
    const relationId = item.coverRelationId || crypto.randomUUID()
    const coverArtist = draft.coverArtist.trim()
    const coverTitle = draft.coverTitle.trim()
    const metadata = {
      title: coverTitle,
      artist: coverArtist,
      artist_credit: coverArtist,
      album: 'Covers - ' + coverArtist,
      album_artist: coverArtist,
      musicbrainz_track_id: match.recordingId,
      musicbrainz_album_id: review.releaseId,
      ...(match.releaseTrackId ? { musicbrainz_release_track_id: match.releaseTrackId } : {}),
      explo_is_cover: '1',
      explo_cover_approved: '1',
      explo_cover_relation_id: relationId,
      explo_cover_title: coverTitle,
      explo_cover_artist: coverArtist,
      explo_cover_original_title: match.releaseTrackTitle || '',
      explo_cover_original_artist: match.releaseArtistCredit || '',
      explo_cover_original_artist_ids: match.releaseArtistIds || '',
      explo_cover_original_recording_id: match.recordingId,
      explo_cover_original_release_id: review.releaseId,
      explo_cover_original_release_title: review.releaseTitle || '',
      explo_cover_original_release_artist: review.releaseArtistCredit || '',
      explo_cover_original_release_artist_ids: (review.releaseArtistCredits || []).map(credit => credit.id).filter(Boolean).join(','),
      ...(review.releaseType ? { release_type: String(review.releaseType).split(' (')[0] } : {}),
      ...(review.releaseStatus ? { release_status: review.releaseStatus } : {}),
      ...(review.releaseGroupId ? { musicbrainz_release_group_id: review.releaseGroupId } : {}),
      ...(review.releaseDate ? { date: review.releaseDate } : {}),
      ...(review.originalDate ? { original_date: review.originalDate } : {}),
    }
    const currentCoverArtist = String(item.artistCredit || item.mainArtist || '').trim()
    if (currentCoverArtist.toLowerCase() !== coverArtist.toLowerCase()) {
      // The old recording's artist IDs must not be left attached to a newly
      // entered cover performer. Original artist IDs are kept in the dedicated
      // EXPLO_COVER_ORIGINAL_ARTIST_IDS field above.
      metadata.musicbrainz_artist_id = ''
      metadata.musicbrainz_artist_ids = ''
      metadata.musicbrainz_album_artist_id = ''
      metadata.musicbrainz_album_artist_ids = ''
    }
    setBusyTrack(item.trackId); setError(''); setMessage('Preparing a rollback-backed metadata proposal. The filename will change only when you keep the proposal.')
    try {
      const proposal = await previewIndependentCoverMetadata(item.relativePath, metadata, item.fileHash)
      setProposals(current => ({ ...current, [item.trackId]: { proposal, relationId, metadata, draft: { ...draft }, review, expectedFileHash: item.fileHash, path: item.relativePath } }))
      setMessage('Cover metadata preview ready. Check every proposed tag below, then apply it. The original file remains recoverable until you choose Keep changes.')
    } catch (err) { setError(err.message || 'Could not prepare cover metadata.') }
    finally { setBusyTrack(null) }
  }

  const applyCover = async item => {
    const entry = proposals[item.trackId]
    if (!entry || busyTrack !== null) return
    setBusyTrack(item.trackId); setError('')
    try {
      const result = await applyIndependentCoverMetadata(entry.proposal.id)
      setApplied(current => ({ ...current, [item.trackId]: result }))
      setMessage('Cover tags are applied with the original file backed up. Choose Keep changes to rename the file and save its cover identity, or Restore changes to revert.')
    } catch (err) { setError(err.message || 'Could not apply cover metadata.') }
    finally { setBusyTrack(null) }
  }

  const finalizeCover = async (item, keep) => {
    const entry = proposals[item.trackId]
    if (!entry || !applied[item.trackId] || busyTrack !== null) return
    setBusyTrack(item.trackId); setError('')
    try {
      if (!keep) {
        await restoreIndependentCoverMetadata(entry.proposal.id)
        setApplied(current => { const next = { ...current }; delete next[item.trackId]; return next })
        setProposals(current => { const next = { ...current }; delete next[item.trackId]; return next })
        setMessage('The original audio file and metadata were restored. No cover relationship was saved.')
      } else {
        const accepted = await keepIndependentCoverMetadata(entry.proposal.id)
        const match = entry.review.tracks[0]
        const relation = {
          trackId: item.trackId,
          expectedFileHash: entry.expectedFileHash,
          coverRelationId: entry.relationId,
          originalTitle: match.releaseTrackTitle || '',
          originalArtistCredit: match.releaseArtistCredit || '',
          originalArtistIds: match.releaseArtistIds || '',
          originalRecordingId: match.recordingId || '',
          originalReleaseId: entry.review.releaseId,
          reviewToken: entry.review.reviewToken,
          coveringArtist: entry.draft.coverArtist.trim(),
          coverTitle: entry.draft.coverTitle.trim(),
          newRelativePath: accepted.path || entry.path,
          evidence: { source: 'independent-covers-workflow', reviewToken: entry.review.reviewToken, releaseId: entry.review.releaseId, recordingId: match.recordingId, originalTitle: match.releaseTrackTitle, originalArtistCredit: match.releaseArtistCredit, reviewedPath: entry.path, reviewedFileHash: entry.expectedFileHash },
        }
        try {
          await persistIndependentCoverRelation(relation)
          setMessage('Cover metadata and filename were saved, and the catalogue cover relationship was persisted.')
          setProposals(current => { const next = { ...current }; delete next[item.trackId]; return next })
          setApplied(current => { const next = { ...current }; delete next[item.trackId]; return next })
          await loadCandidates({ preserve: true })
        } catch (err) {
          setPendingRelations(current => ({ ...current, [item.trackId]: relation }))
          throw err
        }
      }
    } catch (err) { setError(err.message || 'Could not finalize the cover changes.') }
    finally { setBusyTrack(null) }
  }

  const retryRelation = async item => {
    const relation = pendingRelations[item.trackId]
    if (!relation || busyTrack !== null) return
    setBusyTrack(item.trackId); setError('')
    try {
      await persistIndependentCoverRelation(relation)
      setPendingRelations(current => { const next = { ...current }; delete next[item.trackId]; return next })
      setProposals(current => { const next = { ...current }; delete next[item.trackId]; return next })
      setApplied(current => { const next = { ...current }; delete next[item.trackId]; return next })
      setMessage('The pending catalogue cover relationship was saved.')
      await loadCandidates({ preserve: true })
    } catch (err) { setError(err.message || 'The cover relationship is still pending. Do not reindex until it is saved.') }
    finally { setBusyTrack(null) }
  }

  return <div className="space-y-4">
    <div className="flex flex-wrap items-center gap-2">
      <input value={search} onChange={event => { setOffset(0); setSearch(event.target.value) }} placeholder="Filter title, artist, album or path" className="min-w-[220px] flex-1 rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-sm text-white" />
      <label className="flex items-center gap-2 text-xs text-white/65"><input type="checkbox" checked={includeVerified} onChange={event => { setOffset(0); setIncludeVerified(event.target.checked) }} /> Display Verified Releases</label>
      <button type="button" onClick={() => loadCandidates()} disabled={loading || busyTrack !== null} className="rounded-lg border border-white/15 px-3 py-2 text-sm text-white disabled:opacity-40">Refresh</button>
    </div>
    <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-white/55">
      <span>{total} candidate track(s) · {candidates.filter(item => item.isCover).length} marked as covers · {verifiedCount} verified releases on this page</span>
      <span>{loading ? 'Loading…' : 'Independent cover metadata curation'}</span>
    </div>
    {loading ? <p className="py-8 text-center text-sm text-white/50">Loading candidates…</p> : candidates.length === 0 ? <p className="py-8 text-center text-sm text-white/50">No candidate tracks found.</p> : <div className="w-full max-w-full overflow-hidden rounded-lg border border-white/10">
      <table className="w-full table-fixed text-left text-xs">
        <colgroup><col style={{ width: "10%" }} /><col style={{ width: "25%" }} /><col style={{ width: "15%" }} /><col style={{ width: "20%" }} /><col style={{ width: "30%" }} /></colgroup>
        <thead className="bg-white/[0.04] text-white/50"><tr><th className="p-2 break-words">Status</th><th className="p-2 break-words">Track / artist credits</th><th className="p-2 break-words">Current album</th><th className="p-2 break-words">Release identity</th><th className="p-2 break-words">Partition / path</th></tr></thead>
        <tbody>{candidates.map(item => {
          const draft = drafts[item.trackId] || {}
          const review = reviews[item.trackId]
          const match = review?.tracks?.[0]
          const proposalEntry = proposals[item.trackId]
          const isApplied = !!applied[item.trackId]
          return <Fragment key={item.trackId}><tr className="border-t border-white/[0.07] align-top">
            <td className="p-2 break-words"><span className={item.isCover ? 'rounded bg-emerald-400/10 px-2 py-1 text-[10px] font-semibold text-emerald-200' : 'text-white/50'}>{item.isCover ? 'Cover' : 'Unmarked'}</span>{item.verification === 'verified' && <div className="mt-2 text-[10px] text-emerald-200">Verified release</div>}</td>
            <td className="p-2"><div className="flex min-w-0 items-start gap-2"><CoverArtwork path={item.relativePath} /><div className="min-w-0"><div className="break-words font-medium text-white">{item.title}</div><div className="mt-1 break-words text-white/65">{item.artistCredit || item.mainArtist || 'Unknown artist'}</div>{!item.isCover && <div className="mt-1 break-words text-white/40">Primary: {item.mainArtist || 'Unavailable'}</div>}<div className="mt-2 text-[10px] text-white/40">{item.isCover ? 'Cover identity' : 'Not yet marked as a cover'}</div></div></div></td>
            <td className="p-2 break-words"><div className="text-white/80">{item.album || 'No album tag'}</div><div className="mt-1 text-white/40">Original: {item.originalTitle || 'Not recorded'}</div></td>
            <td className="p-2 break-words"><div className={item.verification === 'verified' ? 'text-emerald-200' : 'text-white/65'}>{item.verification === 'verified' ? 'Verified original release' : item.verification || 'No release verification'}</div><div className="mt-1 break-all text-white/40">{item.verifiedReleaseId || 'No release ID'}</div><div className="mt-1 break-all text-[10px] text-white/35">{item.originalRecordingId || 'No original recording ID'}</div></td>
            <td className="p-2 break-words"><div className="text-white/60">{item.relativePath?.startsWith('curated/') ? 'Curated' : item.relativePath?.startsWith('non-curated/') ? 'Non-curated' : 'Partition not identified'}</div><div className="mt-1 break-all text-white/40">{item.relativePath}</div><div className="mt-3 flex min-w-0 flex-wrap items-center gap-2"><button type="button" onClick={() => toggleExpansion(item.trackId)} disabled={busyTrack !== null} className="max-w-full whitespace-normal rounded border border-emerald-300/30 px-2 py-2 text-left text-[11px] text-emerald-100 disabled:opacity-40">{expandedTrackId === item.trackId ? 'Collapse editor' : item.isCover ? 'Edit cover' : 'Mark as cover'}</button>{pendingRelations[item.trackId] && <button type="button" onClick={() => retryRelation(item)} disabled={busyTrack !== null} className="whitespace-nowrap rounded border border-amber-300/30 px-2 py-1 text-[11px] text-amber-100">Retry save</button>}</div></td>
          </tr>{expandedTrackId === item.trackId && <tr><td colSpan={5} className="p-3">
              <div className="space-y-3 rounded-lg border border-white/10 bg-black/20 p-3">
                <div className="flex items-center justify-between gap-2"><div className="text-xs font-semibold text-white">Cover identity and original recording</div><button type="button" onClick={() => toggleExpansion(item.trackId)} className="text-[11px] text-white/55">Collapse</button></div>
                <div className="grid gap-3 md:grid-cols-2">
                  <label className="text-xs text-white/70">Cover artist name<input value={draft.coverArtist || ''} onChange={event => updateDraft(item.trackId, 'coverArtist', event.target.value)} className="mt-1 w-full rounded border border-white/15 bg-black/30 px-3 py-2 text-sm text-white" placeholder="Artist performing this cover" /></label>
                  <label className="text-xs text-white/70">Displayed cover title<input value={draft.coverTitle || ''} onChange={event => updateDraft(item.trackId, 'coverTitle', event.target.value)} className="mt-1 w-full rounded border border-white/15 bg-black/30 px-3 py-2 text-sm text-white" placeholder="This becomes the TITLE tag and filename" /></label>
                  <label className="text-xs text-white/70">MusicBrainz recording UUID<input value={draft.recordingId || ''} onChange={event => updateDraft(item.trackId, 'recordingId', event.target.value)} className="mt-1 w-full rounded border border-white/15 bg-black/30 px-3 py-2 text-xs text-white" placeholder="Original recording UUID" /></label>
                  <label className="text-xs text-white/70">MusicBrainz release UUID<input value={draft.releaseId || ''} onChange={event => updateDraft(item.trackId, 'releaseId', event.target.value)} className="mt-1 w-full rounded border border-white/15 bg-black/30 px-3 py-2 text-xs text-white" placeholder="Original release UUID" /></label>
                </div>
                <div className="flex flex-wrap items-center gap-2"><button type="button" onClick={() => reviewOriginalRelease(item)} disabled={busyTrack !== null} className="rounded border border-white/20 px-3 py-2 text-xs text-white disabled:opacity-40">{busyTrack === item.trackId ? 'Reviewing…' : 'Match original recording'}</button><span className="text-[10px] text-white/40">Both MusicBrainz UUIDs are required. The recording ID must match a track on the selected release.</span></div>
                {review && <div className="space-y-2 rounded border border-white/10 p-3 text-xs text-white/70"><div className="font-semibold text-white">{review.releaseTitle}</div><div>{review.releaseArtistCredit} · {review.releaseType || 'Release type unavailable'} · {review.releaseDate || 'Release date unavailable'}</div><div className="rounded bg-black/20 p-2"><div className="font-semibold text-white/80">Matched original recording</div><div>{match?.releaseTrackTitle || 'No title'} — {match?.releaseArtistCredit || 'No original artist'}</div><div className="mt-1 break-all text-[10px] text-white/45">Recording: {match?.recordingId || '—'} · Match method: {match?.matchedBy || '—'} · File snapshot: {match?.fileSnapshotStatus || '—'}</div></div><button type="button" onClick={() => prepareCover(item)} disabled={busyTrack !== null || !!proposalEntry || isApplied} className="rounded border border-emerald-300/30 px-3 py-2 text-xs text-emerald-100 disabled:opacity-40">Prepare cover metadata</button></div>}
                {proposalEntry && <div className="space-y-2 rounded border border-white/10 p-3"><div className="text-xs font-semibold text-white">Metadata preview · {proposalEntry.proposal.changes?.length || 0} change(s)</div><div className="space-y-1 text-[11px] text-white/65">{(proposalEntry.proposal.changes || []).map(change => <div key={change.field} className="break-words">{change.field}: {change.current || '(empty)'} → {change.proposed || '(empty)'}</div>)}</div>{!isApplied ? <button type="button" onClick={() => applyCover(item)} disabled={busyTrack !== null} className="rounded bg-emerald-500 px-3 py-2 text-xs font-semibold text-black disabled:opacity-40">Apply reviewed cover metadata</button> : <div className="space-y-2"><p className="text-[11px] text-amber-100/80">Metadata applied with rollback backup. Keeping the changes also renames the file to the displayed cover title and cover artist.</p><div className="flex flex-wrap gap-2"><button type="button" onClick={() => finalizeCover(item, true)} disabled={busyTrack !== null} className="rounded bg-white px-3 py-2 text-xs font-semibold text-black">Keep changes</button><button type="button" onClick={() => finalizeCover(item, false)} disabled={busyTrack !== null} className="rounded border border-white/20 px-3 py-2 text-xs text-white">Restore changes</button></div></div>}</div>}
              </div>
            </td></tr>}</Fragment>
        })}</tbody>
      </table>
    </div>}
    <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-white/55"><span>Showing {candidates.length} of {total}</span><div className="flex gap-2"><button type="button" onClick={() => setOffset(value => Math.max(0, value - PAGE_SIZE))} disabled={offset === 0 || loading} className="rounded border border-white/15 px-3 py-2 disabled:opacity-40">Previous</button><button type="button" onClick={() => setOffset(value => value + PAGE_SIZE)} disabled={offset + candidates.length >= total || loading} className="rounded border border-white/15 px-3 py-2 disabled:opacity-40">Next</button></div></div>
    {message && <p className="rounded-lg border border-white/10 bg-white/[0.03] p-3 text-sm text-white/75">{message}</p>}
    {error && <pre className="max-h-48 overflow-auto whitespace-pre-wrap rounded-lg border border-red-400/20 bg-red-500/5 p-3 text-xs text-red-200">{error}</pre>}
  </div>
}
