import { Fragment, useCallback, useEffect, useMemo, useState } from 'react'
import { metadataRepairArtworkURL, fetchAlbumRepairCandidates, fetchVerifiedReleaseRepairCandidates, fetchAlbumRepairGroups, fetchAlbumRepairTracks, fetchAlbumNamePreference, saveAlbumNamePreference, fetchCoverSongCandidates, saveCoverSongRelation, saveCoverSongVerification, fetchAlbumReleaseReview, saveAlbumReleaseVerification, previewManualTrackMetadataRepair, applyTrackMetadataRepairBatch, acceptTrackMetadataRepair, restoreTrackMetadataRepair, recordVerifiedMetadataImprint, runAlbumRepairScan, startAndWaitForMusicCatalogScan, suggestExistingTrackArtwork, suggestExistingTrackYTMusicArtwork, createAlbumArtworkURLProposal, createAlbumArtworkProposal, uploadSearchArtwork } from '../lib/api'

const PAGE_SIZE = 100
const MUSICBRAINZ_ARTIST_UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

const refreshVerifiedEvidence = async entry => {
  const result = await recordVerifiedMetadataImprint(entry.albumId || entry.trackId, entry.releaseId, entry.isTrack)
  const expectedTracks = entry.isTrack ? 1 : (entry.trackIds || []).length
  if (Number(result?.updatedTracks) !== expectedTracks) {
    throw new Error('The server refreshed ' + Number(result?.updatedTracks || 0) + ' of ' + expectedTracks + ' expected verified track snapshots.')
  }
  return result
}

function preferredArtistCredit(credits, preferences) {
  if (!Array.isArray(credits) || !credits.length) return ''
  return credits.map(credit => {
    const id = String(credit.id || '').toLowerCase()
    const preferred = id ? preferences?.[id] : ''
    return String(preferred || credit.name || '') + String(credit.joinPhrase || '')
  }).join('')
}

function formatVerifiedAt(value) {
  const parsed = new Date(value)
  if (Number.isNaN(parsed.getTime())) return value
  return parsed.toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' })
}

function EmbeddedArtwork({ path, size = 'h-12 w-12' }) {
  const [failed, setFailed] = useState(!path)
  if (failed) return <div aria-label="Embedded artwork unavailable" title="No embedded artwork available" className={size + ' flex shrink-0 items-center justify-center rounded-lg border border-white/10 bg-white/[0.04] text-[8px] text-white/40'}>No cover</div>
  return <img src={metadataRepairArtworkURL(path)} alt="Embedded cover artwork" loading="lazy" onError={() => setFailed(true)} className={size + ' shrink-0 rounded-lg bg-white/[0.06] object-cover'} />
}

export default function AlbumRepair() {
  const [rows, setRows] = useState([])
  const [albumGroups, setAlbumGroups] = useState([])
  const [queueView, setQueueView] = useState('singles')
  const [total, setTotal] = useState(0)
  const [offset, setOffset] = useState(0)
  const [search, setSearch] = useState('')
  const [displayVerifiedClassificationReleases, setDisplayVerifiedClassificationReleases] = useState(false)
  const [displayVerifiedMetadataReleases, setDisplayVerifiedMetadataReleases] = useState(false)
  const [displayVerifiedAlbumReleases, setDisplayVerifiedAlbumReleases] = useState(false)
  const [selected, setSelected] = useState({})
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [trackDiagnostics, setTrackDiagnostics] = useState({})
  const [message, setMessage] = useState('')
  const [proposals, setProposals] = useState([])
  const [proposalMode, setProposalMode] = useState('singles')
  const [appliedIds, setAppliedIds] = useState([])
  const [releaseIds, setReleaseIds] = useState({})
  const [reviewRow, setReviewRow] = useState(null)
  const [reviewData, setReviewData] = useState(null)
  const [manualAlbumArtistIDs, setManualAlbumArtistIDs] = useState('')
  const [reviewBusy, setReviewBusy] = useState(false)
  const [imprintSyncPending, setImprintSyncPending] = useState(false)
  const [imprintSyncEntries, setImprintSyncEntries] = useState([])
  const [scanBusy, setScanBusy] = useState(false)
  const [scanResult, setScanResult] = useState(null)
  const [expandedAlbumId, setExpandedAlbumId] = useState(null)
  const [albumPreferenceData, setAlbumPreferenceData] = useState({})
  const [albumPreferenceDrafts, setAlbumPreferenceDrafts] = useState({})
  const [albumPreferenceTracks, setAlbumPreferenceTracks] = useState({})
  const [albumPreferenceLoading, setAlbumPreferenceLoading] = useState({})
  const [albumArtworkSuggestions, setAlbumArtworkSuggestions] = useState({})
  const [albumArtworkLoading, setAlbumArtworkLoading] = useState({})
  const [pendingAlbumPreference, setPendingAlbumPreference] = useState(null)
  const [coverCandidates, setCoverCandidates] = useState([])
  const [coverTotal, setCoverTotal] = useState(0)
  const [coverSearch, setCoverSearch] = useState('')
  const [coverOffset, setCoverOffset] = useState(0)
  const [displayVerifiedCoverReleases, setDisplayVerifiedCoverReleases] = useState(false)
  const [coverDrafts, setCoverDrafts] = useState({})
  const [coverLoading, setCoverLoading] = useState(false)
  const [pendingCoverRelation, setPendingCoverRelation] = useState(null)
  const [coverBusy, setCoverBusy] = useState({})
  const [coverReviews, setCoverReviews] = useState({})

  const selectableRows = useMemo(() => rows.filter(row => !(row.verifiedReleaseId || row.releaseVerification === 'verified') && (!(row.albumMusicBrainzReleaseId || row.trackMusicBrainzAlbumId) || row.releaseVerification === 'rejected')), [rows])
  const selectedRows = useMemo(() => rows.filter(row => selected[row.trackId]), [rows, selected])
  const allSelectableSelected = selectableRows.length > 0 && selectableRows.every(row => !!selected[row.trackId])
  const diagnosticsCount = useMemo(() => Object.values(trackDiagnostics).reduce((count, messages) => count + (messages || []).length, 0), [trackDiagnostics])
  const clearTrackDiagnostics = trackId => setTrackDiagnostics(current => { const next = { ...current }; delete next[trackId]; return next })
  const clearAllTrackDiagnostics = () => setTrackDiagnostics({})

  const load = useCallback(async ({ preserveView = false } = {}) => {
    // Keep the existing table mounted during post-action refreshes. Replacing it
    // with a loading placeholder removes the focused Keep/Restore button and can
    // make the browser jump to the top of the page.
    if (!preserveView) setLoading(true)
    setError('')
    try {
      const result = queueView === 'verified'
        ? await fetchVerifiedReleaseRepairCandidates({ limit: PAGE_SIZE, offset, search, includeVerified: displayVerifiedMetadataReleases })
        : await fetchAlbumRepairCandidates({ limit: PAGE_SIZE, offset, search, includeVerified: displayVerifiedClassificationReleases })
      setRows(result.candidates || [])
      setTotal(Number(result.total) || 0)
      if (!preserveView) setSelected({})
    } catch (err) {
      setError(err.message || 'Could not load Album Repair candidates')
      if (!preserveView) {
        setRows([])
        setTotal(0)
      }
    } finally {
      if (!preserveView) setLoading(false)
    }
  }, [offset, search, displayVerifiedClassificationReleases, displayVerifiedMetadataReleases, queueView])

  useEffect(() => { if (queueView !== 'albums' && queueView !== 'covers') load() }, [load, queueView])


  const runScan = async () => {
    if (scanBusy || busy) return
    setScanBusy(true)
    setError('')
    try {
      // Album Repair must audit the latest catalogue paths and folder-derived
      // track state, not the snapshot from before the last Music Management scan.
      await startAndWaitForMusicCatalogScan()
      const result = await runAlbumRepairScan()
      setScanResult(result)
      setMessage('Album Repair diagnostic scan completed. No files, tags, folders, verification decisions or saved snapshots were changed.')
    } catch (err) {
      setError(err.message || 'Could not scan Album Repair state')
    } finally { setScanBusy(false) }
  }

  const loadGroups = useCallback(async ({ preserveView = false } = {}) => {
    if (!preserveView) setLoading(true)
    setError('')
    try { const result = await fetchAlbumRepairGroups({ includeVerified: displayVerifiedAlbumReleases }); setAlbumGroups(result.groups || []) }
    catch (err) {
      setError(err.message || 'Could not load album metadata consistency queue')
      if (!preserveView) setAlbumGroups([])
    } finally {
      if (!preserveView) setLoading(false)
    }
  }, [displayVerifiedAlbumReleases])

  useEffect(() => { if (queueView === 'albums') loadGroups() }, [queueView, loadGroups])

  const loadCoverCandidates = useCallback(async ({ preserveView = false } = {}) => {
    if (!preserveView) setCoverLoading(true)
    setError('')
    try {
      const result = await fetchCoverSongCandidates({ limit: PAGE_SIZE, offset: coverOffset, search: coverSearch, includeVerified: displayVerifiedCoverReleases })
      setCoverCandidates(result.candidates || [])
      setCoverTotal(Number(result.total) || 0)
      setCoverDrafts(current => {
        const next = { ...current }
        for (const candidate of result.candidates || []) {
          if (!next[candidate.trackId]) next[candidate.trackId] = {
            originalTitle: candidate.originalTitle || candidate.title || '',
            originalArtistCredit: candidate.originalArtistCredit || '',
            originalArtistIDs: candidate.originalArtistIds || '',
            originalRecordingID: candidate.originalRecordingId || '',
            releaseId: candidate.verifiedReleaseId || '',
            verificationEvidence: '',
          }
        }
        return next
      })
    } catch (err) {
      setError(err.message || 'Could not load cover-song review queue')
      if (!preserveView) { setCoverCandidates([]); setCoverTotal(0) }
    } finally { if (!preserveView) setCoverLoading(false) }
  }, [coverOffset, coverSearch, displayVerifiedCoverReleases])

  useEffect(() => { if (queueView === 'covers') loadCoverCandidates() }, [queueView, loadCoverCandidates])

  const openAlbumPreferencePanel = async (album, group) => {
    if (expandedAlbumId === album.albumId) { setExpandedAlbumId(null); return }
    setExpandedAlbumId(album.albumId)
    if (albumPreferenceTracks[album.albumId] && albumPreferenceData[album.albumId]) return
    setAlbumPreferenceLoading(current => ({ ...current, [album.albumId]: true }))
    setError('')
    try {
      const [preferenceResult, trackResult] = await Promise.all([
        fetchAlbumNamePreference(album.albumId),
        fetchAlbumRepairTracks(album.albumId),
      ])
      const preference = preferenceResult.preference || {}
      setAlbumPreferenceData(current => ({ ...current, [album.albumId]: preference }))
      setAlbumPreferenceTracks(current => ({ ...current, [album.albumId]: trackResult.tracks || [] }))
      setAlbumPreferenceDrafts(current => ({
        ...current,
        [album.albumId]: {
          preferenceId: preference.preferenceId || '',
          preferredName: preference.preferredName || album.title || '',
          canonicalAlbumTitle: preference.canonicalAlbumTitle || album.title || '',
          canonicalAlbumArtistCredit: preference.canonicalAlbumArtistCredit || group.albumArtistCredit || '',
          musicBrainzReleaseId: preference.musicBrainzReleaseId || album.releaseId || '',
        },
      }))
    } catch (err) {
      setError(err.message || 'Could not load preferred album name controls')
    } finally {
      setAlbumPreferenceLoading(current => ({ ...current, [album.albumId]: false }))
    }
  }

  const updateAlbumPreferenceDraft = (albumId, field, value) => {
    setAlbumPreferenceDrafts(current => ({ ...current, [albumId]: { ...(current[albumId] || {}), [field]: value } }))
  }

  const previewPreferredAlbumName = async album => {
    if (busy || reviewBusy || proposals.length || appliedIds.length) return
    const draft = albumPreferenceDrafts[album.albumId]
    const tracks = albumPreferenceTracks[album.albumId] || []
    const preferredName = String(draft?.preferredName || '').trim()
    if (!preferredName) { setError('Enter a preferred album name before previewing.'); return }
    if (!tracks.length) { setError('No live tracks were found for this album.'); return }
    const preferenceId = draft.preferenceId || crypto.randomUUID()
    setBusy(true)
    setError('')
    setMessage('Preparing a metadata-only preview for every track in this album. No tags will change until you apply the complete preview.')
    const prepared = []
    const failures = []
    for (const track of tracks) {
      try {
        const proposal = await previewManualTrackMetadataRepair(track.relativePath, {
          album: preferredName,
          explo_preferred_album_id: preferenceId,
        }, track.fileHash || '')
        prepared.push({ trackId: track.trackId, title: track.title, path: track.relativePath, proposal })
      } catch (err) {
        if (String(err.message || '').includes('does not change') || String(err.message || '').includes('no metadata changes')) continue
        failures.push({ trackId: track.trackId, message: track.title + ' (' + track.relativePath + '): ' + (err.message || 'preview failed') })
      }
    }
    if (failures.length) {
      setTrackDiagnostics(current => {
        const next = { ...current }
        for (const failure of failures) next[failure.trackId] = [...(next[failure.trackId] || []), failure.message]
        return next
      })
      setMessage('Preferred album name preview incomplete. Nothing has been applied. Resolve every affected track before retrying.')
      setBusy(false)
      return
    }
    const pending = {
      albumId: album.albumId,
      preferenceId,
      preferredName,
      canonicalAlbumTitle: draft.canonicalAlbumTitle || album.title,
      canonicalAlbumArtistCredit: draft.canonicalAlbumArtistCredit || album.albumArtistCredit || '',
      musicBrainzReleaseId: draft.musicBrainzReleaseId || album.releaseId || '',
      evidence: {
        source: 'album-metadata-review',
        trackIds: tracks.map(track => track.trackId),
        relativePaths: tracks.map(track => track.relativePath),
        fileHashes: tracks.map(track => track.fileHash),
      },
    }
    setPendingAlbumPreference(pending)
    setAlbumPreferenceDrafts(current => ({ ...current, [album.albumId]: { ...draft, preferenceId } }))
    if (!prepared.length) {
      try {
        const saved = await saveAlbumNamePreference(pending)
        setAlbumPreferenceData(current => ({ ...current, [album.albumId]: saved.preference || pending }))
        setPendingAlbumPreference(null)
        setMessage('The preferred album name is already present in every track tag and its durable identity has been confirmed.')
        await loadGroups({ preserveView: true })
      } catch (err) {
        setError('The track tags already match, but the durable preferred album record could not be saved. Retry the save before reindexing. ' + (err.message || ''))
      } finally { setBusy(false) }
      return
    }
    setProposals(prepared)
    setProposalMode('album-preference')
    setAppliedIds([])
    setTrackDiagnostics(current => {
      const next = { ...current }
      for (const item of prepared) next[item.trackId] = [...(next[item.trackId] || []), 'Preferred album name and stable preference ID previewed. No tags have changed yet.']
      return next
    })
    setMessage('Preferred album name preview ready for ' + prepared.length + ' track(s). Review the exact tag changes, apply them, then choose Keep changes to persist the preference.')
    setBusy(false)
  }

  const searchAlbumArtwork = async (album, source) => {
    const tracks = albumPreferenceTracks[album.albumId] || []
    const track = tracks[0]
    if (!track?.relativePath || albumArtworkLoading[album.albumId]) return
    setAlbumArtworkLoading(current => ({ ...current, [album.albumId]: true }))
    setError('')
    try {
      const suggestion = source === 'musicbrainz'
        ? await suggestExistingTrackArtwork(track.relativePath)
        : await suggestExistingTrackYTMusicArtwork(track.relativePath)
      setAlbumArtworkSuggestions(current => ({ ...current, [album.albumId]: { ...(current[album.albumId] || {}), [source]: suggestion } }))
      if (!suggestion.found || !suggestion.coverUrl) setMessage((source === 'musicbrainz' ? 'MusicBrainz' : 'YouTube Music') + ' did not return matching album artwork.')
    } catch (err) {
      setError(err.message || 'Album artwork lookup failed.')
    } finally { setAlbumArtworkLoading(current => ({ ...current, [album.albumId]: false })) }
  }

  const prepareAlbumArtwork = async (album, source, file = null) => {
    if (busy || proposals.length || appliedIds.length) return
    const tracks = albumPreferenceTracks[album.albumId] || []
    const track = tracks[0]
    const draft = albumPreferenceDrafts[album.albumId] || {}
    if (!track?.relativePath || !album.relativePath) { setError('A safe album folder and at least one track are required before preparing artwork.'); return }
    const preferenceId = draft.preferenceId || crypto.randomUUID()
    const preferredName = String(draft.preferredName || album.title || '').trim()
    if (!preferredName) { setError('Set a preferred album name before attaching artwork.'); return }
    setBusy(true)
    setError('')
    setMessage('Preparing album metadata identity and artwork proposals. Nothing will be changed until the complete batch is applied.')
    try {
      const metadataProposals = []
      const failures = []
      for (const item of tracks) {
        try {
          const proposal = await previewManualTrackMetadataRepair(item.relativePath, {
            album: preferredName,
            explo_preferred_album_id: preferenceId,
          }, item.fileHash || '')
          metadataProposals.push({ trackId: item.trackId, title: item.title, path: item.relativePath, proposal })
        } catch (err) {
          if (String(err.message || '').includes('does not change the existing tags')) continue
          failures.push(item.title + ': ' + (err.message || 'metadata preview failed'))
        }
      }
      if (failures.length) throw new Error('Some track metadata previews failed: ' + failures.join('; '))
      let artworkProposal
      let artworkReference = ''
      if (source === 'custom') {
        const uploaded = await uploadSearchArtwork(file)
        artworkProposal = await createAlbumArtworkProposal(track.relativePath, album.relativePath, uploaded.coverPath)
      } else {
        const suggestion = albumArtworkSuggestions[album.albumId]?.[source]
        if (!suggestion?.coverUrl) throw new Error('Choose a returned artwork image before applying it.')
        artworkReference = suggestion.coverUrl
        artworkProposal = await createAlbumArtworkURLProposal(track.relativePath, album.relativePath, suggestion.coverUrl)
      }
      const pending = {
        albumId: album.albumId,
        preferenceId,
        preferredName,
        canonicalAlbumTitle: draft.canonicalAlbumTitle || album.title,
        canonicalAlbumArtistCredit: draft.canonicalAlbumArtistCredit || album.albumArtistCredit || '',
        musicBrainzReleaseId: draft.musicBrainzReleaseId || album.releaseId || '',
        artworkSource: source,
        artworkReference,
        artworkRelativePath: album.relativePath,
        evidence: {
          source: 'album-metadata-review-artwork',
          trackIds: tracks.map(item => item.trackId),
          relativePaths: tracks.map(item => item.relativePath),
          fileHashes: tracks.map(item => item.fileHash),
        },
      }
      const combined = [...metadataProposals, { trackId: track.trackId, title: album.title + ' artwork', path: track.relativePath, proposal: artworkProposal }]
      setPendingAlbumPreference(pending)
      setAlbumPreferenceDrafts(current => ({ ...current, [album.albumId]: { ...draft, preferenceId } }))
      setProposals(combined)
      setProposalMode('album-preference')
      setAppliedIds([])
      setMessage('Album artwork and preferred album identity previews are ready. Apply the complete batch, then choose Keep changes to make them durable.')
    } catch (err) {
      setError(err.message || 'Could not prepare album artwork.')
      setMessage('No album artwork or metadata changes have been applied.')
    } finally { setBusy(false) }
  }

  const retryAlbumPreferenceSave = async () => {
    if (!pendingAlbumPreference || busy) return
    setBusy(true)
    try {
      const saved = await saveAlbumNamePreference(pendingAlbumPreference)
      setAlbumPreferenceData(current => ({ ...current, [pendingAlbumPreference.albumId]: saved.preference || pendingAlbumPreference }))
      setPendingAlbumPreference(null)
      setMessage('Preferred album name and its durable identity have been saved.')
      await loadGroups({ preserveView: true })
    } catch (err) {
      setError('Preferred album metadata tags were kept, but the durable preference record is still pending. Do not reindex until this save succeeds. ' + (err.message || ''))
    } finally { setBusy(false) }
  }

  const updateCoverDraft = (trackId, field, value) => {
    setCoverDrafts(current => ({ ...current, [trackId]: { ...(current[trackId] || {}), [field]: value } }))
    if (field === 'releaseId') setCoverReviews(current => { const next = { ...current }; delete next[trackId]; return next })
  }

  const previewCoverSong = async candidate => {
    if (busy || proposals.length || appliedIds.length) return
    const coveringArtist = String(candidate.mainArtist || candidate.artistCredit || '').trim()
    const coveringArtistCredit = String(candidate.artistCredit || coveringArtist).trim()
    if (!coveringArtist) { setError('The selected recording has no performing artist to use as its cover artist.'); return }
    const relationId = candidate.coverRelationId || crypto.randomUUID()
    const coverAlbumTitle = 'Covers - ' + coveringArtist
    const metadata = {
      title: candidate.title,
      artist: coveringArtistCredit,
      album: coverAlbumTitle,
      album_artist: coveringArtist,
      explo_preferred_album_id: '',
      explo_cover_relation_id: relationId,
      explo_cover_approved: '1',
      explo_cover_original_title: candidate.originalTitle || candidate.title,
      explo_cover_original_artist: candidate.originalArtistCredit || '',
      explo_cover_original_artist_ids: candidate.originalArtistIds || '',
      explo_cover_original_recording_id: candidate.originalRecordingId || '',
    }
    setBusy(true)
    setError('')
    setMessage('Preparing cover marking. The performing artist remains the cover artist; original-song metadata will be supplied by the release review.')
    try {
      const proposal = await previewManualTrackMetadataRepair(candidate.relativePath, metadata, candidate.fileHash || '')
      setPendingCoverRelation({
        trackId: candidate.trackId,
        expectedFileHash: candidate.fileHash,
        coverRelationId: relationId,
        originalTitle: candidate.originalTitle || candidate.title,
        originalArtistCredit: candidate.originalArtistCredit || '',
        originalArtistIDs: candidate.originalArtistIds || '',
        originalRecordingID: candidate.originalRecordingId || '',
        evidence: { source: 'album-repair-cover-marking', reviewedPath: candidate.relativePath, reviewedFileHash: candidate.fileHash },
      })
      setProposals([{ trackId: candidate.trackId, title: candidate.title + ' — cover by ' + coveringArtist, path: candidate.relativePath, proposal }])
      setProposalMode('covers')
      setAppliedIds([])
      setMessage('Cover marking preview ready. Apply it and choose Keep changes to save the cover relationship. Then review the original-song release.')
    } catch (err) {
      if (String(err.message || '').includes('does not change') || String(err.message || '').includes('no metadata changes')) {
        const pending = {
          trackId: candidate.trackId, expectedFileHash: candidate.fileHash, coverRelationId: relationId,
          originalTitle: candidate.originalTitle || candidate.title, originalArtistCredit: candidate.originalArtistCredit || '',
          originalArtistIDs: candidate.originalArtistIds || '', originalRecordingID: candidate.originalRecordingId || '',
          evidence: { source: 'album-repair-cover-marking', reviewedPath: candidate.relativePath, reviewedFileHash: candidate.fileHash },
        }
        setPendingCoverRelation(pending)
        try {
          await saveCoverSongRelation(pending)
          setPendingCoverRelation(null)
          setMessage('This track already has cover tags. The durable cover relationship has been saved.')
          await loadCoverCandidates({ preserveView: true })
        } catch (saveError) {
          setError('The cover tags already match, but saving the durable cover relationship failed. Retry before reindexing. ' + (saveError.message || ''))
        }
      } else setError(err.message || 'Could not preview cover marking.')
    } finally { setBusy(false) }
  }

  const reviewCoverRelease = async candidate => {
    const draft = coverDrafts[candidate.trackId] || {}
    const releaseId = String(draft.releaseId || '').trim()
    if (!candidate.isCover || !candidate.coverRelationId) { setError('Mark this recording as a cover and Keep changes before reviewing its original-song release.'); return }
    if (!releaseId) { setError('Enter the MusicBrainz release UUID for the original song.'); return }
    setCoverBusy(current => ({ ...current, [candidate.trackId]: true }))
    setError('')
    try {
      const review = await fetchAlbumReleaseReview(candidate.trackId, releaseId, true, true)
      if (!review.coverMode || !review.eligible || !review.tracks?.[0]?.matched) {
        throw new Error('The release did not produce one unambiguous original-song track match with a stable file snapshot. No verification or metadata was changed.')
      }
      setCoverReviews(current => ({ ...current, [candidate.trackId]: review }))
      setMessage('Original-song release review is ready. Check the matched title and original artist before confirming.')
    } catch (err) {
      setCoverReviews(current => { const next = { ...current }; delete next[candidate.trackId]; return next })
      setError(err.message || 'Could not review the original-song release.')
    } finally { setCoverBusy(current => ({ ...current, [candidate.trackId]: false })) }
  }

  const confirmCoverRelease = async candidate => {
    const review = coverReviews[candidate.trackId]
    const matched = review?.tracks?.[0]
    const draft = coverDrafts[candidate.trackId] || {}
    if (!review?.eligible || !matched?.matched || !candidate.coverRelationId || String(draft.releaseId || '').trim().toLowerCase() !== String(review.releaseId || '').toLowerCase()) {
      setError('A current eligible cover release review for the entered release ID is required. Review the release again.')
      return
    }
    if (busy || proposals.length || appliedIds.length) return
    const coveringArtist = String(candidate.mainArtist || candidate.artistCredit || '').trim()
    const coveringArtistCredit = String(candidate.artistCredit || coveringArtist).trim()
    const originalTitle = String(matched.releaseTrackTitle || '').trim()
    const originalArtistCredit = String(matched.releaseArtistCredit || '').trim()
    if (!originalTitle || !originalArtistCredit) { setError('The matched MusicBrainz track is missing its original title or artist credit. Nothing was verified.'); return }
    setCoverBusy(current => ({ ...current, [candidate.trackId]: true }))
    setError('')
    try {
      const metadata = {
        title: originalTitle,
        artist: coveringArtistCredit,
        album: 'Covers - ' + coveringArtist,
        album_artist: coveringArtist,
        explo_cover_relation_id: candidate.coverRelationId,
        explo_cover_approved: '1',
        explo_cover_original_title: originalTitle,
        explo_cover_original_artist: originalArtistCredit,
        explo_cover_original_artist_ids: matched.releaseArtistIds || '',
        explo_cover_original_recording_id: matched.recordingId || '',
        release_type: String(review.releaseType || '').split(' (')[0],
        ...(review.releaseDate ? { date: review.releaseDate } : {}),
        ...(review.originalDate ? { original_date: review.originalDate } : {}),
      }
      const pending = {
        trackId: candidate.trackId,
        expectedFileHash: candidate.fileHash,
        coverRelationId: candidate.coverRelationId,
        originalTitle,
        originalArtistCredit,
        originalArtistIDs: matched.releaseArtistIds || '',
        originalRecordingID: matched.recordingId || '',
        evidence: { source: 'musicbrainz-release-review', releaseId: review.releaseId, evidenceHash: review.evidenceHash, reviewedPath: candidate.relativePath, reviewedFileHash: candidate.fileHash },
      }
      let proposal
      try {
        proposal = await previewManualTrackMetadataRepair(candidate.relativePath, metadata, candidate.fileHash || '')
      } catch (previewError) {
        const detail = String(previewError.message || '')
        if (!detail.includes('does not change') && !detail.includes('no metadata changes')) throw previewError
        await saveCoverSongVerification({
          coverRelationId: candidate.coverRelationId, releaseId: review.releaseId, reviewToken: review.reviewToken,
          decision: 'verified', evidence: { source: 'musicbrainz-release-review', evidenceHash: review.evidenceHash, matchedBy: matched.matchedBy },
        })
        await saveCoverSongRelation(pending)
        setMessage('The cover release was verified. Its original-song tags already matched, so the durable relationship was refreshed without rewriting the audio file.')
        setCoverReviews(current => { const next = { ...current }; delete next[candidate.trackId]; return next })
        await loadCoverCandidates({ preserveView: true })
        return
      }
      await saveCoverSongVerification({
        coverRelationId: candidate.coverRelationId,
        releaseId: review.releaseId,
        reviewToken: review.reviewToken,
        decision: 'verified',
        evidence: { source: 'musicbrainz-release-review', evidenceHash: review.evidenceHash, matchedBy: matched.matchedBy },
      })
      setPendingCoverRelation(pending)
      setProposals([{ trackId: candidate.trackId, title: originalTitle + ' — cover by ' + coveringArtist, path: candidate.relativePath, proposal }])
      setProposalMode('covers')
      setAppliedIds([])
      setMessage('Cover release verified. The original-song title, artist and recording identity are ready for a rollback-protected metadata preview. The cover artist remains the performing artist.')
    } catch (err) {
      setError('Cover release verification or metadata preview did not complete. Inspect the cover review state before retrying. ' + (err.message || ''))
    } finally { setCoverBusy(current => ({ ...current, [candidate.trackId]: false })) }
  }

  const retryCoverRelationSave = async () => {
    if (!pendingCoverRelation || busy) return
    setBusy(true)
    try {
      await saveCoverSongRelation(pendingCoverRelation)
      setPendingCoverRelation(null)
      setMessage('Cover relationship saved. Cover approval remains separate from release verification.')
      await loadCoverCandidates({ preserveView: true })
    } catch (err) {
      setError('Cover metadata tags were kept, but the durable cover relationship is still pending. Do not reindex until this save succeeds. ' + (err.message || ''))
    } finally { setBusy(false) }
  }

  const verifyCoverRelease = async candidate => {
    const draft = coverDrafts[candidate.trackId] || {}
    if (!candidate.coverRelationId) { setError('Mark and approve the cover relationship before verifying its release.'); return }
    const notes = String(draft.verificationEvidence || '').trim()
    if (!notes) { setError('Enter the evidence supporting this cover release verification. MusicBrainz is optional; manual evidence is accepted.'); return }
    setCoverBusy(current => ({ ...current, [candidate.trackId]: true }))
    setError('')
    try {
      await saveCoverSongVerification({
        coverRelationId: candidate.coverRelationId,
        releaseId: String(draft.releaseId || '').trim(),
        decision: 'verified',
        evidence: { source: 'manual-review', notes },
      })
      setMessage('Cover release verification saved independently from the approved cover-song relationship.')
      await loadCoverCandidates({ preserveView: true })
    } catch (err) {
      setError(err.message || 'Could not verify the cover release.')
    } finally { setCoverBusy(current => ({ ...current, [candidate.trackId]: false })) }
  }

  const toggle = id => setSelected(current => ({ ...current, [id]: !current[id] }))
  const togglePage = checked => {
    setSelected(current => {
      const next = { ...current }
      for (const row of selectableRows) {
        if (checked) next[row.trackId] = true
        else delete next[row.trackId]
      }
      return next
    })
  }

  const previewSelected = async () => {
    if (!selectedRows.length || busy) return
    setBusy(true)
    setError('')
    setMessage('Preparing metadata-only previews for the explicitly selected tracks…')
    setProposals([])
    setTrackDiagnostics(current => { const next = { ...current }; for (const row of selectedRows) delete next[row.trackId]; return next })
    setProposalMode('singles')
    setAppliedIds([])
    const prepared = []
    const failures = []
    for (const row of selectedRows) {
      if (!row.mainArtist) {
        failures.push({ trackId: row.trackId || row.albumId, message: row.title + ': no primary artist is available; review the artist credit first.' })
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
        failures.push({ trackId: row.trackId, message: row.title + ' (' + row.relativePath + '): ' + (err.message || 'preview failed') })
      }
    }
    setProposals(prepared)
    if (failures.length) {
      setTrackDiagnostics(current => { const next = { ...current }; for (const failure of failures) next[failure.trackId] = [...(next[failure.trackId] || []), failure.message]; return next })
      setMessage('Preview incomplete. Nothing has been applied. Correct the issues under the affected tracks and preview the complete selection again.')
    } else {
      setTrackDiagnostics(current => { const next = { ...current }; for (const item of prepared) next[item.trackId] = [...(next[item.trackId] || []), 'Single classification preview is ready. No file has been changed yet.']; return next })
      setMessage('Preview ready for ' + prepared.length + ' selected track(s). Review the exact changes before applying.')
    }
    setBusy(false)
  }

  const applySelected = async () => {
    if (busy || !proposals.length) return
    setBusy(true)
    setError('')
    try {
      const result = await applyTrackMetadataRepairBatch(proposals.map(item => item.proposal.id))
      const ids = (result.applied || []).map(item => item.id)
      if (ids.length !== proposals.length) throw new Error('The server did not confirm every selected proposal. Keep the repair state open and inspect the proposal statuses before proceeding.')
      setAppliedIds(ids)
      setTrackDiagnostics(current => { const next = { ...current }; for (const item of proposals) next[item.trackId] = [...(next[item.trackId] || []), 'Metadata-only changes were applied with a rollback backup. Awaiting your Keep changes or Restore changes decision.']; return next })
      setMessage('All reviewed metadata changes were applied with backups. No files or folders were moved. Choose Keep changes or Restore changes.')
      if (queueView === 'albums') await loadGroups(); else if (queueView === 'covers') await loadCoverCandidates(); else await load()
    } catch (err) {
      const detail = err.message || 'Could not apply the selected single classifications'
      setTrackDiagnostics(current => { const next = { ...current }; for (const item of proposals) next[item.trackId] = [...(next[item.trackId] || []), 'Batch apply failed; the repair service attempted rollback. Inspect this track\'s proposal and backup status before retrying. ' + detail]; return next })
      setMessage('The batch did not complete successfully. Track-specific recovery details are shown under each affected song.')
    } finally { setBusy(false) }
  }

  const finalize = async keep => {
    if (busy || !appliedIds.length) return
    setBusy(true)
    setError('')
    const failures = []
    let evidenceSyncFailed = false
    for (const id of appliedIds) {
      try {
        if (keep) await acceptTrackMetadataRepair(id)
        else await restoreTrackMetadataRepair(id)
      } catch (err) {
        const item = proposals.find(proposal => proposal.proposal.id === id)
        failures.push({ trackId: item?.trackId, message: (item?.title || id) + ': ' + (err.message || 'operation failed') })
      }
    }
    if (failures.length) {
      setTrackDiagnostics(current => {
        const next = { ...current }
        for (const failure of failures) if (failure.trackId) next[failure.trackId] = [...(next[failure.trackId] || []), failure.message]
        return next
      })
      setMessage('Some proposal backups remain unresolved. The affected tracks show their recovery errors below; do not start another repair until these statuses are reconciled.')
    } else {
      setTrackDiagnostics(current => {
        const next = { ...current }
        for (const item of proposals) next[item.trackId] = [...(next[item.trackId] || []), keep ? 'Metadata changes were kept after review; the rollback backup was finalized.' : 'Original metadata was restored from the rollback backup.']
        return next
      })
      const syncEntries = imprintSyncEntries
      if (syncEntries.length > 0) {
        const failedSyncs = []
        for (const entry of syncEntries) {
          try {
            await refreshVerifiedEvidence(entry)
          } catch (err) {
            failedSyncs.push(entry)
            setTrackDiagnostics(current => {
              const next = { ...current }
              for (const trackId of entry.trackIds || []) next[trackId] = [...(next[trackId] || []), 'File metadata operation completed, but durable verification evidence sync failed: ' + (err.message || 'unknown error')]
              return next
            })
          }
        }
        evidenceSyncFailed = failedSyncs.length > 0
        setImprintSyncEntries(failedSyncs)
        setImprintSyncPending(evidenceSyncFailed)
        setMessage(failedSyncs.length
          ? 'The file operation completed, but durable verification snapshots could not be refreshed for every release. Do not run a database reindex until you retry the remaining evidence syncs.'
          : (keep ? 'Verified metadata was kept and durable file snapshots were refreshed for every repaired release. Run a catalogue scan before reindexing.' : 'Original metadata was restored and durable verification snapshots were refreshed for every repaired release.'))
      } else {
        setMessage(keep ? (proposalMode === 'albums' ? 'The verified album metadata changes were kept. Run a catalogue scan before reviewing Folder Integrity.' : proposalMode === 'album-preference' ? 'The preferred album name and/or artwork metadata changes were kept. The durable preference is being saved for reindex recovery.' : proposalMode === 'covers' ? 'The cover metadata changes were kept. The durable cover relationship is being saved separately from release verification.' : 'The selected single classifications were kept. Run Folder Integrity separately to review physical folder moves.') : 'The selected metadata changes were restored.')
      }
      if (keep && pendingAlbumPreference) {
        try {
          const saved = await saveAlbumNamePreference(pendingAlbumPreference)
          setAlbumPreferenceData(current => ({ ...current, [pendingAlbumPreference.albumId]: saved.preference || pendingAlbumPreference }))
          setPendingAlbumPreference(null)
          setMessage('Metadata changes were kept and the preferred album name was saved as a durable identity for reindexing.')
        } catch (err) {
          setError('The metadata tags were kept, but saving the durable preferred album record failed. Use Retry preferred album save before reindexing. ' + (err.message || ''))
        }
      } else if (!keep) {
        setPendingAlbumPreference(null)
      }
      if (keep && pendingCoverRelation) {
        try {
          await saveCoverSongRelation(pendingCoverRelation)
          setPendingCoverRelation(null)
          setMessage('Cover metadata was kept and its original-song relationship was saved. Release verification remains separate.')
          await loadCoverCandidates({ preserveView: true })
        } catch (err) {
          setError('Cover metadata tags were kept, but the durable cover relationship could not be saved. Use Retry cover relationship save before reindexing. ' + (err.message || ''))
        }
      } else if (!keep) {
        setPendingCoverRelation(null)
      }
      setAppliedIds([])
      setProposals([])
      // Refresh data in place without unmounting the list or clearing the
      // user's selection/filter/page state. Stable row keys preserve scroll.
      if (!evidenceSyncFailed) {
        if (queueView === 'albums') await loadGroups({ preserveView: true }); else if (queueView === 'covers') await loadCoverCandidates({ preserveView: true }); else await load({ preserveView: true })
      }
      setProposalMode('singles')
    }
    setBusy(false)
  }

  const previewAlbumMetadata = async (sourceReview = reviewData, allowDuringReview = false, artistIDsOverride = manualAlbumArtistIDs) => {
    if (!sourceReview?.eligible || busy || (reviewBusy && !allowDuringReview)) return
    const diagnosticTrackId = sourceReview.tracks?.[0]?.trackId || reviewRow?.trackId
    const isSingleRelease = String(sourceReview.releaseType || '').split(' (')[0].trim().toLowerCase() === 'single'
    const artistIDSource = artistIDsOverride.trim() || sourceReview.albumArtistMusicBrainzId || ''
    const artistIDs = artistIDSource.split(/[;,]/).map(value => value.trim()).filter(Boolean)
    let resolvedArtistIDs = ''
    // Album/EP imprinting needs the complete ordered release-level album
    // artist ID set. A Single instead uses the track's primary artist and its
    // Singles collection identity below; requiring release-level IDs here
    // incorrectly blocks its automatic metadata imprint and snapshot refresh.
    if (!isSingleRelease) {
      if (!artistIDs.length) {
        setTrackDiagnostics(current => ({ ...current, [diagnosticTrackId]: [...(current[diagnosticTrackId] || []), 'MusicBrainz did not provide a complete album-artist ID set. Enter the correct UUIDs before applying album metadata.'] }))
        return
      }
      if (artistIDs.some(id => !MUSICBRAINZ_ARTIST_UUID.test(id))) {
        setTrackDiagnostics(current => ({ ...current, [diagnosticTrackId]: [...(current[diagnosticTrackId] || []), 'Every album-artist MusicBrainz ID must be a valid UUID. Separate multiple IDs with semicolons or commas.'] }))
        return
      }
      if (artistIDs.length !== (sourceReview.releaseArtistCredits?.length || 0)) {
        setTrackDiagnostics(current => ({ ...current, [diagnosticTrackId]: [...(current[diagnosticTrackId] || []), 'Provide exactly one album-artist UUID for each ordered MusicBrainz album artist credit.'] }))
        return
      }
      if (new Set(artistIDs.map(id => id.toLowerCase())).size !== artistIDs.length) {
        setTrackDiagnostics(current => ({ ...current, [diagnosticTrackId]: [...(current[diagnosticTrackId] || []), 'Album-artist UUIDs must be unique and follow the MusicBrainz credit order.'] }))
        return
      }
      resolvedArtistIDs = artistIDs.map(id => id.toLowerCase()).join(';')
    }
    setBusy(true); setError(''); setMessage('Preparing metadata-only previews for every track in this verified release…')
    setProposals([]); setProposalMode('albums'); setAppliedIds([])
    const prepared = []; const failures = []
    const preferredNames = sourceReview.preferredArtistNames || {}
    const preferredReleaseArtistCredit = preferredArtistCredit(sourceReview.releaseArtistCredits, preferredNames) || sourceReview.releaseArtistCredit
    const metadata = {
      // A single release has no album title. Do not copy the single/track name
      // into ALBUM; keep its MusicBrainz release identity in the dedicated IDs.
      album: isSingleRelease ? '' : sourceReview.releaseTitle,
      album_artist: isSingleRelease ? '' : preferredReleaseArtistCredit,
      album_artist_credit: isSingleRelease ? '' : preferredReleaseArtistCredit,
      musicbrainz_album_id: sourceReview.releaseId,
      ...(!isSingleRelease ? { musicbrainz_album_artist_ids: artistIDs.map(id => id.toLowerCase()).join(';') } : {}),
      explo_verified: '1',
      explo_verification_version: '1',
      explo_verification_method: 'musicbrainz-release-review',
      explo_verified_at: new Date().toISOString(),
      ...(sourceReview.evidenceHash ? { explo_evidence_hash: sourceReview.evidenceHash } : {}),
    }
    if (sourceReview.releaseGroupId) metadata.musicbrainz_release_group_id = sourceReview.releaseGroupId
    if (sourceReview.releaseType) metadata.release_type = sourceReview.releaseType.split(' (')[0]
    if (sourceReview.releaseStatus) metadata.release_status = sourceReview.releaseStatus
    if (sourceReview.releaseDate) metadata.date = sourceReview.releaseDate
    if (sourceReview.originalDate) metadata.original_date = sourceReview.originalDate
    for (const track of sourceReview.tracks || []) {
      const trackMetadata = { ...metadata }
      if (isSingleRelease) {
        const primaryArtist = String(track.primaryArtist || '').trim()
        const primaryCredit = (track.releaseArtistCredits || []).find(credit => String(credit.name || '').trim().toLowerCase() === primaryArtist.toLowerCase())
          || (sourceReview.releaseArtistCredits || []).find(credit => String(credit.name || '').trim().toLowerCase() === primaryArtist.toLowerCase())
        const primaryArtistID = String(track.primaryArtistMusicBrainzId || primaryCredit?.id || '').trim()
        const primaryArtistIDForName = primaryArtistID.toLowerCase()
        const preferredPrimaryArtist = preferredNames[primaryArtistIDForName] || primaryArtist
        const collectionID = String(track.singleCollectionId || '').trim()
        if (!primaryArtist || !collectionID) {
          failures.push({ trackId: track.trackId, message: (track.localTitle || 'Track') + ': no stable primary-artist Singles collection identity is available. Nothing will be imprinted.' })
          continue
        }
        trackMetadata.album = 'Singles - ' + preferredPrimaryArtist
        trackMetadata.album_artist = preferredPrimaryArtist
        trackMetadata.album_artist_credit = preferredPrimaryArtist
        trackMetadata.explo_single_collection_id = collectionID
        if (MUSICBRAINZ_ARTIST_UUID.test(primaryArtistID)) trackMetadata.musicbrainz_album_artist_id = primaryArtistID.toLowerCase()
      }
      // Recording ID and release-track ID are distinct MusicBrainz identities.
      if (track.recordingId) trackMetadata.musicbrainz_track_id = track.recordingId
      if (track.releaseTrackId) trackMetadata.musicbrainz_release_track_id = track.releaseTrackId
      // Only verified release artist credits are used. The complete display
      // credit and ordered artist IDs are preserved; no separators are parsed.
      const preferredTrackArtistCredit = preferredArtistCredit(track.releaseArtistCredits, preferredNames) || track.releaseArtistCredit
      if (preferredTrackArtistCredit) {
        trackMetadata.artist = preferredTrackArtistCredit
        trackMetadata.artist_credit = preferredTrackArtistCredit
      }
      if (track.releaseArtistIds) {
        const ids = track.releaseArtistIds.split(';').filter(Boolean)
        if (ids.length && ids.every(id => MUSICBRAINZ_ARTIST_UUID.test(id))) {
          trackMetadata.musicbrainz_artist_ids = [...new Set(ids.map(id => id.toLowerCase()))].join(';')
        }
      }
      try {
        if (!track.fileHash) throw new Error('No indexed SHA-256 snapshot is available. Run a successful catalogue scan before applying release metadata.')
        const proposal = await previewManualTrackMetadataRepair(track.relativePath, trackMetadata, track.fileHash)
        prepared.push({ trackId: track.trackId, title: track.localTitle, path: track.relativePath, proposal })
      } catch (err) {
        if ((err.message || '').includes('does not change the existing tags')) continue
        failures.push({ trackId: track.trackId, message: track.localTitle + ' (' + track.relativePath + '): ' + (err.message || 'preview failed') })
      }
    }
    if (failures.length) {
      setTrackDiagnostics(current => {
        const next = { ...current }
        for (const failure of failures) next[failure.trackId] = [...(next[failure.trackId] || []), failure.message]
        return next
      })
      setMessage('Album metadata preview incomplete. Nothing has been applied. Resolve the issues under the affected tracks and preview the complete album again.')
    } else if (!prepared.length) {
      setMessage('All reviewed album and track metadata already matches the verified MusicBrainz release. No changes are needed.')
    } else {
      setProposals(prepared)
      setTrackDiagnostics(current => { const next = { ...current }; for (const item of prepared) next[item.trackId] = [...(next[item.trackId] || []), 'Verified release metadata preview is ready. No audio tags have been changed yet.']; return next })
      setMessage('Preview ready for ' + prepared.length + ' track(s), including recording IDs and verified artist credits where supplied. Review the exact tag changes before applying.')
    }
    setBusy(false)
    return failures.length ? null : prepared
  }

  const imprintVerifiedMetadata = async (sourceReview, allowDuringReview = false, artistIDsOverride = manualAlbumArtistIDs) => {
    const prepared = await previewAlbumMetadata(sourceReview, allowDuringReview, artistIDsOverride)
    if (!Array.isArray(prepared)) return
    const syncEntry = { albumId: sourceReview.albumId || 0, trackId: sourceReview.trackId || 0, releaseId: sourceReview.releaseId, isTrack: !sourceReview.albumId, trackIds: (sourceReview.tracks || []).map(track => track.trackId) }
    setImprintSyncEntries([syncEntry])
    if (prepared.length === 0) {
      // A fresh explicit review may find that every portable tag is already
      // correct (for example, an older version wrote some of them). Refresh
      // the durable whole-file snapshots anyway, otherwise the next reindex
      // would keep treating this successfully reconciled release as stale.
      setBusy(true)
      try {
        await refreshVerifiedEvidence(syncEntry)
        setImprintSyncEntries([])
        setImprintSyncPending(false)
        setMessage('All verified metadata tags already match. Durable file snapshots were refreshed; run a catalogue scan before reindexing.')
        if (queueView === 'albums') await loadGroups(); else await load()
      } catch (err) {
        setImprintSyncPending(true)
        setMessage('The metadata already matches, but the durable file snapshots could not be refreshed. Do not run a database reindex until you retry the evidence sync. ' + (err.message || ''))
      } finally { setBusy(false) }
      return
    }
    setBusy(true)
    try {
      const applied = await applyTrackMetadataRepairBatch(prepared.map(item => item.proposal.id))
      const ids = (applied.applied || []).map(item => item.id)
      if (ids.length !== prepared.length) throw new Error('The server did not confirm every verified metadata proposal. Inspect proposal recovery state before proceeding.')
      setAppliedIds(ids)
      setTrackDiagnostics(current => {
        const next = { ...current }
        for (const item of prepared) next[item.trackId] = [...(next[item.trackId] || []), 'Verified metadata was imprinted with rollback backups after your explicit release confirmation. Review the changes and choose Keep or Restore.']
        return next
      })
      setMessage('Verified metadata was imprinted automatically. Original files are backed up; review the exact changes below, then choose Keep changes or Restore changes. Do not run a catalogue reindex until this choice is completed.')
    } catch (err) {
      setImprintSyncEntries([])
      setMessage('The verified metadata preview was created, but automatic imprinting did not complete. The repair service attempted rollback; inspect each affected track before retrying. ' + (err.message || ''))
    } finally { setBusy(false) }
  }

  const repairVerifiedSinglesMetadata = async () => {
    if (busy || reviewBusy || loading || imprintSyncPending || appliedIds.length > 0) return
    const verifiedRows = rows.filter(row => row.verifiedReleaseId || row.releaseVerification === 'verified')
    if (!verifiedRows.length) {
      setMessage('There are no verified releases on this page to repair.')
      return
    }
    setReviewBusy(true)
    setError('')
    setMessage('Checking verified releases and preparing a complete metadata-only repair preview. No files will change unless every eligible preview succeeds.')
    const allPrepared = []
    const syncEntries = []
    const failures = []
    let singleCount = 0
    const seenReleases = new Set()
    try {
      for (const row of verifiedRows) {
        const rowAlbum = String(row.album || '').trim().toLowerCase()
        const declaredSingle = String(row.releaseType || '').split(' (')[0].trim().toLowerCase() === 'single' || rowAlbum === 'single' || rowAlbum.startsWith('singles -')
        const knownNonSingle = !!String(row.releaseType || '').trim() && !declaredSingle
        if (knownNonSingle) continue
        const releaseId = (row.verifiedReleaseId || (declaredSingle ? row.trackMusicBrainzAlbumId : row.albumMusicBrainzReleaseId) || row.trackMusicBrainzAlbumId || row.albumMusicBrainzReleaseId || row.releaseId || '').trim()
        const trackScoped = Number(row.trackId) > 0
        const releaseKey = (trackScoped ? row.trackId : row.albumId || row.trackId || 'unknown') + ':' + releaseId
        if (seenReleases.has(releaseKey)) continue
        seenReleases.add(releaseKey)
        if (!releaseId) {
          if (declaredSingle || !knownNonSingle) failures.push({ trackId: row.trackId || row.albumId, message: 'Verified release has no stored MusicBrainz release ID; it requires manual reconciliation.' })
          continue
        }
        if (!trackScoped) {
          if (declaredSingle) failures.push({ trackId: row.trackId || row.albumId, message: 'This verified Single has no safely mapped track identity and requires manual reconciliation.' })
          continue
        }
        try {
          let review
          try {
            review = await fetchAlbumReleaseReview(row.trackId, releaseId, true)
          } catch (err) {
            const notSingle = String(err.message || '').includes('standalone track review requires a MusicBrainz Single release')
            if (!declaredSingle && notSingle) continue
            throw err
          }
          const isSingle = String(review.releaseType || '').split(' (')[0].trim().toLowerCase() === 'single'
          if (!isSingle) continue
          if (row.releaseVerification !== 'verified') {
            failures.push({ trackId: row.trackId || row.albumId, message: 'This verified Single needs revalidation or reconciliation. Review it individually before batch metadata repair.' })
            continue
          }
          if (review.decision !== 'verified' || !review.eligible) {
            failures.push({ trackId: row.trackId, message: 'Previously verified Single no longer has a complete current file/release match. It was not changed; review it individually.' })
            continue
          }
          singleCount++
          const prepared = await previewAlbumMetadata(review, true, '')
          if (!Array.isArray(prepared)) {
            failures.push({ trackId: row.trackId, message: 'Metadata preview failed for this verified Single. No batch changes were applied.' })
            continue
          }
          allPrepared.push(...prepared)
          syncEntries.push({
            albumId: review.albumId || 0,
            trackId: review.trackId || 0,
            releaseId: review.releaseId,
            isTrack: !review.albumId,
            trackIds: (review.tracks || []).map(track => track.trackId)
          })
        } catch (err) {
          failures.push({ trackId: row.trackId, message: 'Could not reconcile this verified Single: ' + (err.message || 'review failed') })
        }
      }
      if (failures.length > 0) {
        setProposals([])
        setImprintSyncEntries([])
        setMessage('Legacy Singles repair stopped before applying anything because one or more verified records need individual attention. Resolve the listed diagnostics and retry the page.')
        setTrackDiagnostics(current => {
          const next = { ...current }
          for (const failure of failures) next[failure.trackId] = [...(next[failure.trackId] || []), failure.message]
          return next
        })
        return
      }
      if (singleCount === 0) {
        setMessage('No verified MusicBrainz Single releases were found on this page.')
        return
      }
      setProposalMode('albums')
      setProposals(allPrepared)
      setAppliedIds([])
      setImprintSyncEntries(syncEntries)
      if (allPrepared.length === 0) {
        const failedSyncs = []
        for (const entry of syncEntries) {
          try {
            await refreshVerifiedEvidence(entry)
          } catch {
            failedSyncs.push(entry)
          }
        }
        setImprintSyncEntries(failedSyncs)
        setImprintSyncPending(failedSyncs.length > 0)
        setMessage(failedSyncs.length
          ? 'All tags already matched, but some durable verification snapshots could not be refreshed. Retry evidence sync before any reindex.'
          : 'All verified Singles already have the required metadata. Durable file snapshots were refreshed for every release.')
        if (!failedSyncs.length) { if (queueView === 'albums') await loadGroups(); else await load() }
        return
      }
      setBusy(true)
      try {
        const applied = await applyTrackMetadataRepairBatch(allPrepared.map(item => item.proposal.id))
        const ids = (applied.applied || []).map(item => item.id)
        if (ids.length !== allPrepared.length) throw new Error('The server did not confirm every proposal; inspect recovery state before proceeding.')
        setAppliedIds(ids)
        setImprintSyncPending(false)
        setTrackDiagnostics(current => {
          const next = { ...current }
          for (const item of allPrepared) next[item.trackId] = [...(next[item.trackId] || []), 'Legacy verified-Single metadata was applied with rollback protection. Review the exact changes and choose Keep or Restore.']
          return next
        })
        setMessage('Legacy verified-Single metadata was applied as one rollback-protected batch. Review every proposed tag change, then choose Keep or Restore. Do not reindex until that choice and evidence sync are complete.')
      } catch (err) {
        setProposals([])
        setImprintSyncEntries([])
        setMessage('Legacy Singles repair batch failed. The repair service attempted rollback; inspect each affected track before retrying. ' + (err.message || ''))
      } finally { setBusy(false) }
    } finally {
      setReviewBusy(false)
    }
  }

  const reviewRelease = async row => {
    const rowAlbum = String(row.album || '').trim().toLowerCase()
    const declaredSingle = String(row.releaseType || '').split(' (')[0].trim().toLowerCase() === 'single' || rowAlbum === 'single' || rowAlbum.startsWith('singles -')
    const currentID = row.verifiedReleaseId || (declaredSingle ? row.trackMusicBrainzAlbumId : row.albumMusicBrainzReleaseId) || row.albumMusicBrainzReleaseId || row.trackMusicBrainzAlbumId || row.releaseId || ''
    const releaseId = (releaseIds[row.trackId] || currentID).trim()
    setReviewRow(row); setReviewData(null); setManualAlbumArtistIDs('')
    setTrackDiagnostics(current => ({ ...current, [row.trackId]: [] }))
    if (!releaseId) {
      setTrackDiagnostics(current => ({ ...current, [row.trackId]: ['Enter a MusicBrainz release UUID to look it up. No release ID is inferred or assigned automatically.'] }))
      return
    }
    setReviewBusy(true)
    try {
      let result
      const shouldDiscoverTypeFromTrack = (queueView === 'singles' || queueView === 'verified') && Number(row.trackId) > 0
      if (shouldDiscoverTypeFromTrack) {
        // First inspect the actual MusicBrainz release type. The queue name
        // must never force a release into the Single-only verification path.
        const trackReview = await fetchAlbumReleaseReview(row.trackId, releaseId, true)
        const primaryType = String(trackReview.releaseType || '').split(' (')[0].trim().toLowerCase()
        if (primaryType === 'single') {
          result = trackReview
        } else if (row.albumId > 0) {
          // EPs and Albums share the album-scoped verification workflow. It
          // validates the complete local album against the complete release.
          result = await fetchAlbumReleaseReview(row.albumId, releaseId, false)
        } else {
          throw new Error('MusicBrainz identifies this as an ' + (primaryType || 'EP/Album') + ', but this track is not attached to a catalogue album group. Restore its album grouping before verifying the full release.')
        }
      } else {
        result = await fetchAlbumReleaseReview(row.albumId || row.trackId, releaseId, !row.albumId)
        const primaryType = String(result.releaseType || '').split(' (')[0].trim().toLowerCase()
        if (primaryType !== 'single' && !result.albumId) {
          throw new Error('This EP/Album must be reviewed as a complete catalogue album, not as a standalone track.')
        }
      }
      setReviewData(result)
      setReleaseIds(current => ({ ...current, [row.trackId]: releaseId }))
      const perTrack = {}
      for (const track of result.tracks || []) {
        const messages = []
        if (!track.matched) messages.push('No unambiguous MusicBrainz track match was found. Recording ID was checked first; original title, artist credit and position were used only as fallback evidence. This track will not receive inferred IDs.')
        else messages.push('MusicBrainz track matched by ' + (track.matchedBy || 'verified evidence') + '.')
        if (track.matched && !track.releaseArtistIds) messages.push('MusicBrainz did not provide a complete valid artist-ID set for this track; existing track artist IDs will be preserved.')
        if (track.matched && !track.releaseArtistCredit) messages.push('MusicBrainz did not provide a track-specific artist credit; the existing track artist and artist IDs will be preserved.')
        if (!track.fileHash) {
          const snapshotMessages = {
            'catalogue-hash-missing': 'The catalogue has no stored SHA-256 hash for this file. Run a successful catalogue scan before confirming this release.',
            'catalogue-hash-stale': 'The live file SHA-256 differs from the catalogue snapshot. The review is blocked until a catalogue scan refreshes the track metadata and hash.',
            'unsafe-path': 'The stored track path failed tenant-root or symlink safety validation. Correct the path and run a catalogue scan before reviewing this release.',
            'missing-file': 'The indexed audio file is missing from its stored path. Restore or safely relocate it, then scan the library.',
            'not-a-regular-file': 'The indexed path is not a regular audio file. Correct the filesystem entry before reviewing this release.',
            'hash-error': 'The live audio file could not be hashed. Check file access and run a successful catalogue scan before confirming.'
          }
          messages.push(snapshotMessages[track.fileSnapshotStatus] || 'No stable live SHA-256 snapshot is available. Run a successful catalogue scan before applying metadata to this file.')
        }
        perTrack[track.trackId] = messages
      }
      setTrackDiagnostics(current => ({ ...current, ...perTrack }))
      if (queueView === 'verified' && row.releaseVerification === 'verified' && result.decision === 'verified' && result.eligible) {
        await imprintVerifiedMetadata(result, true, '')
      }
    } catch (err) {
      setTrackDiagnostics(current => ({ ...current, [row.trackId]: [(err.message || 'MusicBrainz release lookup failed') + '. The release remains pending review; no verification or metadata was changed.'] }))
    } finally { setReviewBusy(false) }
  }
  const saveReleaseDecision = async decision => {
    if (!reviewRow || reviewBusy || (decision === 'verified' && (!reviewData || !reviewData.eligible))) return
    const releaseId = (reviewData?.releaseId || releaseIds[reviewRow.trackId] || reviewRow.verifiedReleaseId || reviewRow.albumMusicBrainzReleaseId || reviewRow.trackMusicBrainzAlbumId || reviewRow.releaseId || '').trim()
    if (!releaseId) {
      setTrackDiagnostics(current => ({ ...current, [reviewRow.trackId]: [...(current[reviewRow.trackId] || []), 'Enter a MusicBrainz release UUID before saving a decision.'] }))
      return
    }
    setReviewBusy(true)
    try {
      const savedDecision = await saveAlbumReleaseVerification(reviewData.albumId || reviewData.trackId, releaseId, decision, reviewData?.reviewToken, decision === 'verified' ? manualAlbumArtistIDs : '', !reviewData.albumId)
      if (decision === 'verified' && reviewData?.eligible) {
        const approvedArtistIDs = manualAlbumArtistIDs.split(/[;,]/).map(id => id.trim().toLowerCase()).filter(Boolean)
        const approvedReview = {
          ...reviewData,
          decision: 'verified',
          evidenceHash: savedDecision?.evidenceHash || reviewData.evidenceHash,
          ...(approvedArtistIDs.length ? {
            albumArtistMusicBrainzId: approvedArtistIDs.join(';'),
            releaseArtistCredits: (reviewData.releaseArtistCredits || []).map((credit, index) => ({ ...credit, id: approvedArtistIDs[index] || credit.id })),
          } : {}),
        }
        setReviewData(approvedReview)
        setTrackDiagnostics(current => ({ ...current, [reviewRow.trackId]: [...(current[reviewRow.trackId] || []), 'Release verification was saved. Preparing and safely applying the metadata imprint from the exact approved MusicBrainz evidence.'] }))
        setReviewBusy(false)
        await imprintVerifiedMetadata(approvedReview, true, manualAlbumArtistIDs)
      } else {
        setTrackDiagnostics(current => ({ ...current, [reviewRow.trackId]: [...(current[reviewRow.trackId] || []), 'This release ID was explicitly rejected for this tenant.'] }))
        setReviewData(null); setReviewRow(null)
      }
      // A verified metadata imprint changes the file bytes before the user
      // chooses Keep or Restore. Do not reload the repair queue against the
      // pre-imprint ledger snapshot during that pending window; finalize()
      // refreshes the durable snapshot and then reloads the queue.
      if (decision !== 'verified') {
        if (queueView === 'albums') await loadGroups(); else await load()
      }
    } catch (err) {
      setTrackDiagnostics(current => ({ ...current, [reviewRow.trackId]: [...(current[reviewRow.trackId] || []), err.message || 'Could not save release review decision'] }))
    } finally { setReviewBusy(false) }
  }

const releaseReviewPanel = reviewRow && <div className="space-y-3 rounded-lg border border-white/15 bg-white/[0.03] p-3">
      <div className="flex items-center justify-between gap-2"><h3 className="text-sm font-semibold text-white">MusicBrainz release review · {reviewRow.album}</h3><button type="button" onClick={() => { setReviewRow(null); setReviewData(null) }} className="text-xs text-white/50">Close</button></div>
      {reviewBusy && <p className="text-xs text-white/60">Looking up the release and its complete track listing…</p>}
      {!reviewData && !reviewBusy && <div className="space-y-2 text-xs text-white/60"><p>The release could not be loaded or has not been looked up yet. A provider error is not proof that the ID is incorrect; it remains pending unless you explicitly reject it.</p><button type="button" onClick={() => saveReleaseDecision('rejected')} disabled={reviewBusy || !(releaseIds[reviewRow.trackId] || reviewRow.verifiedReleaseId || reviewRow.albumMusicBrainzReleaseId || reviewRow.trackMusicBrainzAlbumId || reviewRow.releaseId)} className="rounded border border-amber-300/30 px-3 py-2 text-amber-100 disabled:opacity-35">Mark this ID rejected manually</button></div>}
      {reviewData && <div className="space-y-2 text-xs text-white/75">
        <div className="text-sm font-medium text-white">{reviewData.releaseTitle}</div>
        <div>{reviewData.releaseArtistCredit} · Release date: {reviewData.releaseDate || 'Unavailable'} · Original date: {reviewData.originalDate || 'Unavailable'} · {reviewData.releaseStatus || 'Status unavailable'}</div><div>Release type: {reviewData.releaseType || 'Not specified by MusicBrainz'}</div>
        <div className="space-y-1 rounded bg-black/20 p-2"><div className="font-semibold text-white/80">Verified release artist IDs</div>{(reviewData.releaseArtistCredits || []).map((credit, index) => <div key={index} className="flex flex-wrap gap-x-2"><span>{credit.name || 'Unnamed artist'}:</span><span className="font-mono text-white/65">{credit.id || 'No MusicBrainz artist ID supplied'}</span></div>)}<p className="text-white/45">Automatic assignment uses the complete ordered artist-credit ID set. If MusicBrainz omits any ID, enter the complete correct set manually below.</p></div>
        <label className="block space-y-1"><span className="font-semibold text-white/80">Manual MusicBrainz artist ID(s) — optional override</span><input value={manualAlbumArtistIDs} onChange={event => setManualAlbumArtistIDs(event.target.value)} placeholder={reviewData.albumArtistMusicBrainzId || 'Enter artist UUID; separate multiple IDs with semicolons'} className="w-full rounded border border-white/15 bg-black/30 px-3 py-2 font-mono text-xs text-white placeholder:text-white/30" /><span className="text-white/45">Leave blank to use the verified release IDs automatically. Manual IDs are applied to every track returned by this release review.</span></label>
        <div>Album title: {reviewData.titleMatches ? 'match' : 'does not match'} · Album artist: {reviewData.artistMatches ? 'match' : 'does not match'}</div>{(!reviewData.titleMatches || !reviewData.artistMatches) && <p className="text-amber-200">The album-level title/artist differs from this release. These fields will be corrected only in the separate metadata preview after you confirm the release.</p>}
        <div>Local tracks matched: {reviewData.matchedTrackCount}/{reviewData.localTrackCount} · Stable file snapshots: {reviewData.safeFileHashCount}/{reviewData.localTrackCount} · MusicBrainz release tracks: {reviewData.releaseTrackCount}</div>
        <div className="max-h-48 space-y-2 overflow-auto rounded bg-black/20 p-2">{(reviewData.tracks || []).map((track, index) => <div key={index} className="border-b border-white/[0.06] pb-2 last:border-0"><div className="flex items-center justify-between gap-2"><div className="flex min-w-0 items-center gap-2"><EmbeddedArtwork path={track.relativePath} size="h-9 w-9" /><span>{track.localTitle} — {track.localArtist}<span className="ml-2 text-[10px] text-white/35">local position {track.discNumber || '—'}.{track.trackNumber || '—'}</span></span></div><span className={track.matched ? 'shrink-0 text-emerald-200' : 'shrink-0 text-amber-200'}>{track.matched ? 'Matched (' + (track.matchedBy || 'text') + ')' : 'No match'}</span></div>{track.matched && <div className="ml-11 mt-1 space-y-0.5 break-all text-[10px] text-white/45"><div>MusicBrainz: {track.releaseTrackTitle || '—'} — {track.releaseArtistCredit || 'No track artist credit'}</div><div>Recording ID: {track.recordingId || 'Not supplied'} · Release track ID: {track.releaseTrackId || 'Not supplied'}</div><div>Track artist IDs: {track.releaseArtistIds || 'Incomplete / unavailable'}</div></div>}</div>)}</div>
        <div className="space-y-1 rounded bg-black/20 p-2"><div className="font-semibold text-white/80">MusicBrainz release track listing</div><div className="max-h-48 space-y-1 overflow-auto">{(reviewData.releaseTracks || []).map((track, index) => <div key={index} className="flex justify-between gap-2"><span>{track.discNumber}.{track.trackNumber} · {track.title} — {track.artistCredit}</span><span className="text-white/35">{track.recordingId ? 'Recording ID' : ''}</span></div>)}</div></div>
        {queueView === 'verified' && reviewRow.releaseVerification === 'needs-revalidation' && <p className="text-amber-200">This older verification could not be safely reattached to the current file snapshots. Review the current MusicBrainz match and confirm the release again before any metadata is imprinted.</p>}
        {reviewData.decision && <p>Previously saved decision: {reviewData.decision}</p>}
        <div className="flex flex-wrap gap-2"><button type="button" onClick={() => saveReleaseDecision('verified')} disabled={reviewBusy || !reviewData.eligible} className="rounded bg-emerald-500 px-3 py-2 font-semibold text-black disabled:opacity-35">Confirm correct release</button><button type="button" onClick={() => saveReleaseDecision('rejected')} disabled={reviewBusy} className="rounded border border-amber-300/30 px-3 py-2 text-amber-100 disabled:opacity-35">Reject this ID</button></div>
        {!reviewData.eligible && <p className="text-amber-200">This release cannot be marked verified until every local track has a unique match and a stable indexed file hash. Album title or artist differences are allowed and will be included in the reviewed metadata preview.</p>}
        {reviewData.eligible && reviewData.decision !== 'verified' && <p className="text-white/55">Confirm the release first; metadata application is enabled only after the verified decision is saved.</p>}
        {reviewData.eligible && reviewData.decision === 'verified' && <button type="button" onClick={previewAlbumMetadata} disabled={busy || reviewBusy} className="rounded bg-white px-3 py-2 text-xs font-semibold text-black disabled:opacity-40">{reviewData.albumId ? 'Preview verified release metadata for all tracks' : 'Preview verified Single metadata for this track'}</button>}
        {proposals.length > 0 && proposalMode === 'albums' && <div className="mt-3 space-y-3 rounded-lg border border-white/10 bg-black/20 p-3">
          <h4 className="text-sm font-semibold text-white">Metadata preview · {proposals.length} track(s)</h4>
          {proposals.map(item => <div key={item.trackId} className="flex items-start gap-3 border-b border-white/[0.07] pb-2 last:border-0"><EmbeddedArtwork path={item.path} /><div className="min-w-0"><div className="text-sm text-white">{item.title}</div><div className="mt-1 break-all text-xs text-white/45">{item.path}</div><div className="mt-1 text-xs text-white/65">{(item.proposal.changes || []).map(change => change.field + ': ' + (change.current || '(empty)') + ' → ' + (change.proposed || '(empty)')).join(' · ')}</div></div></div>)}
          {appliedIds.length === 0 && <button type="button" onClick={applySelected} disabled={busy || !proposals.length} className="rounded-lg bg-emerald-500 px-4 py-2 text-sm font-semibold text-black disabled:opacity-40">Apply reviewed metadata changes</button>}
          {appliedIds.length > 0 && <p className="text-xs text-amber-100/80">Changes are applied but not finalized. Keep changes preserves the imprint; Restore changes returns the original files.</p>}
        </div>}
        {appliedIds.length > 0 && proposalMode === 'albums' && <div className="flex flex-wrap gap-2 rounded-lg border border-amber-300/20 bg-amber-300/[0.04] p-3">
          <button type="button" onClick={() => finalize(true)} disabled={busy} className="rounded-lg bg-white px-4 py-2 text-sm font-semibold text-black disabled:opacity-40">Keep changes</button>
          <button type="button" onClick={() => finalize(false)} disabled={busy} className="rounded-lg border border-white/20 px-4 py-2 text-sm text-white disabled:opacity-40">Restore changes</button>
        </div>}
      </div>}
    </div>

  return <section className="space-y-4 rounded-xl border border-white/10 bg-[#111] p-4">
    <div>
      <h2 className="text-lg font-semibold text-white">Album Repair</h2>
      <p className="mt-1 text-sm text-white/55">Classify releases using their actual MusicBrainz primary type. Review Release first identifies whether the release is a Single, EP or Album, then routes Singles through track-scoped verification and EPs/Albums through complete album-scoped verification. EPs and Albums share the same workflow. Manual Single classification remains available for tracks without a verified MusicBrainz Single. This workflow changes embedded metadata only; Folder Integrity remains responsible for moving files.</p>
    </div>
    <div className="flex flex-wrap gap-2">
      <button type="button" onClick={() => setQueueView('singles')} className={queueView === 'singles' ? 'rounded-lg bg-white px-3 py-2 text-xs font-semibold text-black' : 'rounded-lg border border-white/15 px-3 py-2 text-xs text-white/70'}>Release Classification</button>
      <button type="button" onClick={() => { setOffset(0); setQueueView('verified') }} className={queueView === 'verified' ? 'rounded-lg bg-white px-3 py-2 text-xs font-semibold text-black' : 'rounded-lg border border-white/15 px-3 py-2 text-xs text-white/70'}>Verified metadata repair</button>
      <button type="button" onClick={() => setQueueView('albums')} className={queueView === 'albums' ? 'rounded-lg bg-white px-3 py-2 text-xs font-semibold text-black' : 'rounded-lg border border-white/15 px-3 py-2 text-xs text-white/70'}>Album metadata review</button>
      <button type="button" onClick={() => { setCoverOffset(0); setQueueView('covers') }} className={queueView === 'covers' ? 'rounded-lg bg-white px-3 py-2 text-xs font-semibold text-black' : 'rounded-lg border border-white/15 px-3 py-2 text-xs text-white/70'}>Covers</button>
    </div>
    <div className="flex flex-wrap items-center gap-2">
      <button type="button" onClick={runScan} disabled={scanBusy || busy || loading || reviewBusy || appliedIds.length > 0} className="rounded-lg border border-emerald-300/30 px-3 py-2 text-sm text-emerald-100 disabled:opacity-40">{scanBusy ? 'Scanning…' : 'Scan Album Repair'}</button>
      <span className="text-xs text-white/45">Audits ordinary candidates and verified-release evidence without changing files or saved verification data.</span>
    </div>
    {scanResult && <div className="space-y-2 rounded-lg border border-white/10 bg-white/[0.03] p-3">
      <div className="flex flex-wrap items-center justify-between gap-2"><h3 className="text-sm font-semibold text-white">Album Repair scan report</h3><span className="text-[10px] text-white/40">Scanned {new Date(scanResult.scannedAt).toLocaleString()}</span></div>
      <div className="grid grid-cols-2 gap-2 text-xs sm:grid-cols-3 lg:grid-cols-4">
        <div><div className="text-white/45">Verified candidates</div><div className="text-base text-white">{scanResult.verifiedCandidates}</div></div>
        <div><div className="text-white/45">Verified and consistent</div><div className="text-base text-emerald-200">{scanResult.verifiedAndConsistent}</div></div>
        <div><div className="text-white/45">Needs revalidation</div><div className="text-base text-amber-200">{scanResult.needsRevalidation}</div></div>
        <div><div className="text-white/45">Needs reconciliation</div><div className="text-base text-amber-200">{scanResult.needsReconciliation}</div></div>
        <div><div className="text-white/45">Ordinary candidates</div><div className="text-base text-white">{scanResult.ordinaryCandidates}</div></div>
        <div><div className="text-white/45">Missing primary artist</div><div className="text-base text-white">{scanResult.missingPrimaryArtist}</div></div>
        <div><div className="text-white/45">Missing album artist</div><div className="text-base text-white">{scanResult.missingAlbumArtist}</div></div>
        <div><div className="text-white/45">Diagnostic findings</div><div className="text-base text-white">{(scanResult.issues || []).length}</div></div>
      </div>
      {(scanResult.issues || []).length === 0 ? <p className="text-xs text-white/55">No unresolved verification or artist-relationship findings were detected by this scan.</p> : <div className="max-h-72 space-y-2 overflow-auto">{scanResult.issues.map((issue, index) => <div key={issue.trackId + ':' + issue.status + ':' + index} className="rounded border border-white/[0.07] p-2 text-xs"><div className="font-medium text-white">{issue.title || 'Unmapped verified release'} · {issue.artistCredit || issue.mainArtist || 'Unknown artist'}</div><div className="mt-1 text-white/55">{issue.album || 'No current album'} · {issue.status}</div><p className="mt-1 text-amber-100/75">{issue.reason}</p><div className="mt-1 break-all text-[10px] text-white/35">{issue.relativePath || issue.releaseId || 'No current file mapping'}</div></div>)}</div>}
    </div>}
    {(queueView === 'singles' || queueView === 'verified') && <>
    <div className="flex flex-wrap items-center gap-2">
      <input value={search} onChange={event => { setOffset(0); setSearch(event.target.value) }} placeholder="Filter title, artist, album or path" className="min-w-[220px] flex-1 rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-sm text-white" />
      <button type="button" onClick={load} disabled={loading || busy} className="rounded-lg border border-white/15 px-3 py-2 text-sm text-white disabled:opacity-40">Refresh</button>
      <button type="button" onClick={clearAllTrackDiagnostics} disabled={diagnosticsCount === 0} title="Clear the displayed diagnostics for all tracks; does not change proposals or repair state" className="rounded-lg border border-white/15 px-3 py-2 text-sm text-white/70 disabled:opacity-30">Clear all diagnostics{diagnosticsCount > 0 ? ' (' + diagnosticsCount + ')' : ''}</button>
    </div>
    <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-white/55">
      <span>{queueView === 'verified' ? rows.length + ' verified track(s) on this page · refresh to check for missing imprints' : total + ' candidate track(s) · ' + selectedRows.length + ' selected on this page'}</span>
      <div className="flex flex-wrap items-center gap-4">
        {queueView === 'singles' && <label className="flex items-center gap-2"><input type="checkbox" checked={displayVerifiedClassificationReleases} onChange={event => { setOffset(0); setDisplayVerifiedClassificationReleases(event.target.checked) }} /> Display Verified Releases</label>}
        {queueView === 'verified' && <label className="flex items-center gap-2"><input type="checkbox" checked={displayVerifiedMetadataReleases} onChange={event => { setOffset(0); setDisplayVerifiedMetadataReleases(event.target.checked) }} /> Display Verified Releases</label>}
        {queueView === 'singles' && <label className="flex items-center gap-2"><input type="checkbox" checked={allSelectableSelected} disabled={!selectableRows.length} onChange={event => togglePage(event.target.checked)} /> Select this page</label>}
      </div>
    </div>
    {loading ? <p className="py-8 text-center text-sm text-white/50">Loading candidates…</p> : rows.length === 0 ? <p className="py-8 text-center text-sm text-white/50">No candidate tracks found.</p> : <div className="overflow-x-auto rounded-lg border border-white/10">
      <table className="w-full min-w-[760px] text-left text-xs">
        <thead className="bg-white/[0.04] text-white/50"><tr><th className="p-3">Select</th><th className="p-3">Track / artist credits</th><th className="p-3">Current album</th><th className="p-3">Release identity</th><th className="p-3">Partition / path</th></tr></thead>
        <tbody>{rows.map(row => <Fragment key={row.trackId}><tr className="border-t border-white/[0.07] align-top">
          <td className="p-3">{queueView === 'singles' && (row.releaseVerification === 'verified' ? <span className="rounded bg-emerald-400/10 px-2 py-1 text-[10px] font-semibold text-emerald-200">Verified</span> : <input type="checkbox" checked={!!selected[row.trackId]} disabled={!selectableRows.some(item => item.trackId === row.trackId)} onChange={() => toggle(row.trackId)} aria-label={'Select ' + row.title} />)}{queueView === 'verified' && <span className={row.releaseVerification === 'verified' ? 'text-emerald-200' : 'text-amber-200'}>{row.releaseVerification === 'verified' ? 'Verified' : row.releaseVerification === 'needs-revalidation' ? 'Revalidation required' : 'Reconciliation required'}</span>}</td>
          <td className="p-3"><div className="flex items-start gap-3"><EmbeddedArtwork path={row.relativePath} /><div className="min-w-0"><div className="font-medium text-white">{row.title}</div><div className="mt-1 text-white/65">{row.artistCredit || row.mainArtist || 'Unknown artist'}</div><div className="mt-1 text-white/40">Primary: {row.mainArtist || 'Unavailable'}</div>{(trackDiagnostics[row.trackId] || []).length > 0 && <details className="mt-2 rounded border border-amber-300/20 bg-amber-300/[0.04] p-2"><summary className="cursor-pointer text-[10px] text-amber-100">Track diagnostics ({trackDiagnostics[row.trackId].length})</summary><div className="mt-2 flex justify-end"><button type="button" onClick={() => clearTrackDiagnostics(row.trackId)} className="rounded border border-white/15 px-2 py-1 text-[10px] text-white/65 hover:text-white" title="Clear the displayed diagnostics for this track only">Clear this track</button></div><ul className="mt-2 list-disc space-y-1 pl-4 text-[10px] text-amber-100/85">{trackDiagnostics[row.trackId].map((diagnostic, index) => <li key={index} className="break-words">{diagnostic}</li>)}</ul></details>}</div></div></td>
          <td className="p-3"><div className="text-white/80">{row.releaseVerification === 'verified' && (String(row.releaseType || '').split(' (')[0].trim().toLowerCase() === 'single' || String(row.album || '').trim().toLowerCase() === 'single' || String(row.album || '').trim().toLowerCase().startsWith('singles -')) ? 'Singles - ' + (row.mainArtist || row.albumArtistCredit || 'Unknown artist') : (row.album || 'No album tag')}</div><div className="mt-1 text-white/40">Album artist: {row.albumArtistCredit || 'Not set'}</div></td>
          <td className="p-3"><div className={row.releaseVerification === 'verified' ? 'text-emerald-200' : !row.albumId && queueView === 'singles' ? 'text-amber-200' : row.releaseVerification === 'needs-revalidation' || row.releaseVerification === 'unresolved' || row.releaseVerification === 'rejected' ? 'text-amber-200' : 'text-white/65'}>{row.releaseVerification === 'verified' ? 'Verified release' : !row.albumId && queueView === 'singles' ? 'Standalone single · track review' : row.releaseVerification === 'needs-revalidation' ? 'Needs revalidation' : row.releaseVerification === 'unresolved' ? 'Manual reconciliation required' : row.releaseVerification === 'rejected' ? 'ID rejected' : (row.albumMusicBrainzReleaseId || row.trackMusicBrainzAlbumId) ? 'Needs release review' : 'No release ID'}</div><div className="mt-1 break-all text-white/40">{row.verifiedReleaseId || ((queueView === 'singles' || String(row.releaseType || '').split(' (')[0].trim().toLowerCase() === 'single' || String(row.album || '').trim().toLowerCase() === 'single' || String(row.album || '').trim().toLowerCase().startsWith('singles -')) ? row.trackMusicBrainzAlbumId : row.albumMusicBrainzReleaseId) || row.trackMusicBrainzAlbumId || row.albumMusicBrainzReleaseId || '—'}</div>{row.repairReason && <div className="mt-2 text-[10px] leading-relaxed text-amber-100/70">{row.repairReason}</div>}<input value={releaseIds[row.trackId] ?? (row.verifiedReleaseId || ((queueView === 'singles' || String(row.releaseType || '').split(' (')[0].trim().toLowerCase() === 'single' || String(row.album || '').trim().toLowerCase() === 'single' || String(row.album || '').trim().toLowerCase().startsWith('singles -')) ? row.trackMusicBrainzAlbumId : row.albumMusicBrainzReleaseId) || row.trackMusicBrainzAlbumId || row.albumMusicBrainzReleaseId || '')} onChange={event => setReleaseIds(current => ({ ...current, [row.trackId]: event.target.value }))} placeholder="MusicBrainz release UUID" className="mt-2 w-full min-w-[180px] rounded border border-white/10 bg-black/30 px-2 py-1 text-[11px] text-white" />{row.trackId > 0 ? <button type="button" onClick={() => reviewRelease(row)} disabled={busy || reviewBusy || appliedIds.length > 0} className="mt-2 rounded border border-white/15 px-2 py-1 text-[11px] text-white disabled:opacity-40">Review Release</button> : <p className="mt-2 text-[10px] text-amber-100/70">This saved verification has no safely mapped current track. Reconcile its file identity before opening a review.</p>}</td>
          <td className="p-3"><div className="text-white/60">{row.curated ? 'Curated' : 'Non-curated'}</div><div className="mt-1 break-all text-white/40">{row.relativePath}</div><div className="mt-2 text-[10px] text-white/55"><span className="text-white/35">Last verified:</span> {row.verificationTagStatus === 'date' && row.lastVerifiedAt ? formatVerifiedAt(row.lastVerifiedAt) : row.verificationTagStatus === 'never' ? 'Never' : row.verificationTagStatus === 'date-missing' ? 'Date missing' : 'Unavailable'}</div></td>
        </tr>{reviewRow?.trackId === row.trackId && <tr><td colSpan={5} className="px-3 pb-3">{releaseReviewPanel}</td></tr>}</Fragment>)}</tbody>
      </table>
    </div>}
    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="flex gap-2">
        <button type="button" onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))} disabled={offset === 0 || loading || busy} className="rounded-lg border border-white/10 px-3 py-2 text-xs text-white disabled:opacity-30">Previous</button>
        <button type="button" onClick={() => setOffset(offset + PAGE_SIZE)} disabled={offset + PAGE_SIZE >= total || loading || busy} className="rounded-lg border border-white/10 px-3 py-2 text-xs text-white disabled:opacity-30">Next</button>
      </div>
      <button type="button" onClick={previewSelected} disabled={!selectedRows.length || busy || appliedIds.length > 0} className="rounded-lg bg-white px-4 py-2 text-sm font-semibold text-black disabled:opacity-35">{busy ? 'Working…' : 'Preview selected as Singles'}</button>
    </div>
    </>}
    {queueView === 'albums' && releaseReviewPanel}
    {queueView === 'verified' && <div className="space-y-2">
      <p className="text-xs text-white/50">This queue is reconstructed from the durable verification ledger, including records that could not be reattached during reindex. Open a release to fetch current MusicBrainz evidence again. Records with changed snapshots require a fresh confirmation before metadata is imprinted; missing or split track paths are shown for manual reconciliation.</p>
      <button type="button" onClick={repairVerifiedSinglesMetadata} disabled={busy || reviewBusy || loading || imprintSyncPending || appliedIds.length > 0} className="rounded-lg border border-amber-300/30 px-3 py-2 text-xs font-medium text-amber-100 disabled:opacity-40">{reviewBusy ? 'Preparing repair…' : 'Repair verified Singles metadata on this page'}</button>
    </div>}
    {imprintSyncPending && imprintSyncEntries.length > 0 && <button type="button" onClick={async () => {
      if (busy) return
      setBusy(true)
      const failed = []
      try {
        for (const entry of imprintSyncEntries) {
          try { await refreshVerifiedEvidence(entry) }
          catch { failed.push(entry) }
        }
        setImprintSyncEntries(failed)
        setImprintSyncPending(failed.length > 0)
        setMessage(failed.length ? 'Some verified evidence snapshots still could not be refreshed. Do not reindex yet.' : 'All outstanding verified file snapshots were refreshed successfully. Run a successful catalogue scan before any reindex.')
        if (!failed.length) { if (queueView === 'albums') await loadGroups({ preserveView: true }); else if (queueView === 'covers') await loadCoverCandidates({ preserveView: true }); else await load({ preserveView: true }) }
      } finally { setBusy(false) }
    }} disabled={busy} className="rounded border border-amber-300/30 px-3 py-2 text-xs text-amber-100 disabled:opacity-40">Retry verified evidence sync ({imprintSyncEntries.length})</button>}
    {message && <p className="rounded-lg border border-white/10 bg-white/[0.03] p-3 text-sm text-white/75">{message}</p>}
    {error && <pre className="max-h-48 overflow-auto whitespace-pre-wrap rounded-lg border border-red-400/20 bg-red-500/5 p-3 text-xs text-red-200">{error}</pre>}
    {proposals.length > 0 && proposalMode !== 'albums' && <div className="space-y-3 rounded-lg border border-white/10 p-3">
      <h3 className="text-sm font-semibold text-white">Preview · {proposals.length} selected track(s)</h3>
      {proposals.map(item => <div key={item.trackId} className="flex items-start gap-3 border-b border-white/[0.07] pb-2 last:border-0"><EmbeddedArtwork path={item.path} /><div className="min-w-0"><div className="text-sm text-white">{item.title}</div><div className="mt-1 text-xs text-white/45">{item.path}</div><div className="mt-1 text-xs text-white/65">{(item.proposal.changes || []).map(change => change.field + ': ' + (change.current || '(empty)') + ' → ' + (change.proposed || '(empty)')).join(' · ')}</div></div></div>)}
      {appliedIds.length === 0 && <button type="button" onClick={applySelected} disabled={busy || !proposals.length} className="rounded-lg bg-emerald-500 px-4 py-2 text-sm font-semibold text-black disabled:opacity-40">Apply all reviewed metadata changes</button>}
      {appliedIds.length > 0 && <p className="text-xs text-amber-100/80">Changes are applied but not finalized. Keep changes preserves the imprint; Restore changes returns the original files.</p>}
    </div>}
    {appliedIds.length > 0 && proposalMode !== 'albums' && <div className="flex flex-wrap gap-2 rounded-lg border border-amber-300/20 bg-amber-300/[0.04] p-3">
      <button type="button" onClick={() => finalize(true)} disabled={busy} className="rounded-lg bg-white px-4 py-2 text-sm font-semibold text-black disabled:opacity-40">Keep changes</button>
      <button type="button" onClick={() => finalize(false)} disabled={busy} className="rounded-lg border border-white/20 px-4 py-2 text-sm text-white disabled:opacity-40">Restore changes</button>
    </div>}
    {queueView === 'albums' && <div className="space-y-3">
      {pendingAlbumPreference && <div className="flex flex-wrap items-center justify-between gap-2 rounded border border-amber-300/25 bg-amber-300/[0.04] p-3"><span className="text-xs text-amber-100">Preferred album tags were kept, but the durable preference record still needs saving. Do not reindex yet.</span><button type="button" onClick={retryAlbumPreferenceSave} disabled={busy} className="rounded border border-amber-200/30 px-3 py-2 text-xs text-amber-100 disabled:opacity-40">Retry preferred album save</button></div>}
      <p className="text-[10px] text-white/45">This is a catalogue metadata and release-consistency review, grouped by normalized album title and album-artist identity. It is not a raw folder inventory.</p><div className="flex flex-wrap items-center justify-between gap-2 text-xs text-white/55"><span>{albumGroups.reduce((count, group) => count + (group.albums || []).length, 0)} catalogue album(s) across {albumGroups.length} identity group(s) {displayVerifiedAlbumReleases ? 'shown' : 'non-verified albums shown'}</span><div className="flex flex-wrap items-center gap-3"><label className="flex items-center gap-2 text-white/65"><input type="checkbox" checked={displayVerifiedAlbumReleases} onChange={event => { setOffset(0); setDisplayVerifiedAlbumReleases(event.target.checked) }} /> Display Verified Releases</label><button type="button" onClick={loadGroups} disabled={loading || reviewBusy} className="rounded border border-white/15 px-3 py-2 text-white disabled:opacity-40">Refresh groups</button></div></div>
      {loading ? <p className="py-8 text-center text-sm text-white/50">Loading album groups…</p> : albumGroups.length === 0 ? <p className="py-8 text-center text-sm text-white/50">No album metadata review groups found for the current filter.</p> : albumGroups.map(group => <div key={group.key} className="space-y-2 rounded-lg border border-white/10 p-3">
        <div className="text-sm font-semibold text-white">{group.albums[0]?.title || group.normalizedTitle}</div><div className="text-xs text-white/50">Album artist: {group.albumArtistCredit || 'Not set'} · {group.albums.length} catalogue album identity/identities</div>
        {group.albums.map(album => <div key={album.albumId} className="border-t border-white/[0.07] pt-2">
          <button type="button" onClick={() => openAlbumPreferencePanel(album, group)} className="flex w-full flex-wrap items-center justify-between gap-3 rounded px-2 py-2 text-left hover:bg-white/[0.03]">
            <span className="min-w-0"><span className="block text-xs text-white/85">{album.title} · {album.trackCount} track(s)</span><span className="mt-1 block break-all text-[11px] text-white/40">{album.relativePath}</span><span className="mt-1 block break-all text-[11px] text-white/50">Release: {album.verifiedReleaseId || album.releaseId || 'Missing'} · Release group: {album.releaseGroupId || 'Missing'} · Album artist ID: {album.albumArtistMusicBrainzId || 'Missing'} · Release year: {album.releaseYear || 'Missing'} · Original date: {album.releaseDate || 'Not set'}</span></span>
            <span className="flex shrink-0 items-center gap-2"><span className={album.verification === 'verified' ? 'text-emerald-200' : 'text-amber-200'}>{album.verification}</span><span className="text-[11px] text-white/55">{expandedAlbumId === album.albumId ? 'Hide album options' : 'Album options & release review'}</span></span>
          </button>
          {expandedAlbumId === album.albumId && <div className="mt-2 space-y-3 rounded-lg border border-white/10 bg-black/20 p-3">
            {albumPreferenceLoading[album.albumId] ? <p className="text-xs text-white/55">Loading album metadata and track snapshots…</p> : <>
              <div className="grid gap-2 md:grid-cols-[1fr_auto] md:items-end">
                <label className="block text-xs text-white/70">Preferred album name
                  <input value={albumPreferenceDrafts[album.albumId]?.preferredName ?? album.title} onChange={event => updateAlbumPreferenceDraft(album.albumId, 'preferredName', event.target.value)} className="mt-1 w-full rounded border border-white/15 bg-black/30 px-3 py-2 text-sm text-white" placeholder="Album name shown by Navidrome" />
                  <span className="mt-1 block text-[10px] text-white/40">Written to each track's ALBUM tag with a stable Explo preference ID so the name can be restored after reindexing.</span>
                </label>
                <button type="button" onClick={() => previewPreferredAlbumName(album)} disabled={busy || reviewBusy || proposals.length > 0 || appliedIds.length > 0 || !(albumPreferenceTracks[album.albumId] || []).length} className="rounded border border-white/20 px-3 py-2 text-xs text-white disabled:opacity-40">Preview preferred name</button>
              </div>
              <div className="rounded border border-white/10 p-3">
                <div className="mb-2 text-xs font-semibold text-white/75">Album cover art</div>
                <div className="flex flex-wrap gap-2">
                  <button type="button" onClick={() => searchAlbumArtwork(album, 'musicbrainz')} disabled={busy || albumArtworkLoading[album.albumId]} className="rounded border border-white/15 px-3 py-2 text-xs text-white disabled:opacity-40">{albumArtworkLoading[album.albumId] ? 'Searching…' : 'Find with MusicBrainz'}</button>
                  <button type="button" onClick={() => searchAlbumArtwork(album, 'ytmusic')} disabled={busy || albumArtworkLoading[album.albumId]} className="rounded border border-white/15 px-3 py-2 text-xs text-white disabled:opacity-40">Find with YouTube Music</button>
                  <label className="cursor-pointer rounded border border-white/15 px-3 py-2 text-xs text-white">Upload custom cover<input type="file" accept="image/*" className="hidden" disabled={busy || proposals.length > 0 || appliedIds.length > 0} onChange={event => { const file = event.target.files?.[0]; if (file) prepareAlbumArtwork(album, 'custom', file); event.target.value = '' }} /></label>
                </div>
                {['musicbrainz','ytmusic'].map(source => {
                  const suggestion = albumArtworkSuggestions[album.albumId]?.[source]
                  return suggestion?.coverUrl ? <div key={source} className="mt-3 flex items-center gap-3 rounded border border-white/10 p-2">
                    <img src={suggestion.coverUrl} alt={source === 'musicbrainz' ? 'MusicBrainz artwork suggestion' : 'YouTube Music artwork suggestion'} className="h-16 w-16 rounded object-cover" />
                    <div className="min-w-0 flex-1"><div className="text-xs text-white">{source === 'musicbrainz' ? 'MusicBrainz suggestion' : 'YouTube Music suggestion'}</div><div className="mt-1 break-all text-[10px] text-white/40">{suggestion.releaseTitle || suggestion.title || suggestion.source || ''}</div></div>
                    <button type="button" onClick={() => prepareAlbumArtwork(album, source)} disabled={busy || proposals.length > 0 || appliedIds.length > 0} className="rounded border border-white/20 px-2 py-1 text-[11px] text-white disabled:opacity-40">Use this cover</button>
                  </div> : null
                })}
              </div>
              <div className="grid gap-2 md:grid-cols-[1fr_auto] md:items-end">
                <label className="block text-xs text-white/70">MusicBrainz release UUID
                  <input value={releaseIds[album.albumId] ?? (album.verifiedReleaseId || album.releaseId || '')} onChange={event => setReleaseIds(current => ({ ...current, [album.albumId]: event.target.value }))} placeholder="MusicBrainz release UUID" className="mt-1 w-full rounded border border-white/10 bg-black/30 px-2 py-2 text-[11px] text-white" />
                </label>
                <button type="button" onClick={() => reviewRelease({ ...album, trackId: album.albumId, album: album.title, albumMusicBrainzReleaseId: album.releaseId })} disabled={reviewBusy || busy} className="rounded border border-white/15 px-3 py-2 text-xs text-white disabled:opacity-40">Review release</button>
              </div>
              <div className="text-[10px] text-white/40">Preferred album names and artwork are independent of MusicBrainz release verification. All track changes use preview, batch apply, and Keep/Restore safeguards.</div>
            </>}
          </div>}
        </div>)}
      </div>)}
    </div>}
    {queueView === 'covers' && <div className="space-y-3">
      {pendingCoverRelation && <div className="flex flex-wrap items-center justify-between gap-2 rounded border border-amber-300/25 bg-amber-300/[0.04] p-3">
        <span className="text-xs text-amber-100">Cover metadata tags were kept, but the durable cover relationship still needs saving. Do not reindex yet.</span>
        <button type="button" onClick={retryCoverRelationSave} disabled={busy} className="rounded border border-amber-200/30 px-3 py-2 text-xs text-amber-100 disabled:opacity-40">Retry cover relationship save</button>
      </div>}
      <div className="rounded-lg border border-white/10 bg-white/[0.02] p-3">
        <p className="text-xs leading-relaxed text-white/60">Mark a recording as a cover even when the covering artist or recording is absent from MusicBrainz. The performing artist remains the covering artist; the original song and original artist are stored separately. Cover approval does not verify a release.</p>
        <div className="mt-3 flex flex-wrap gap-2">
          <input value={coverSearch} onChange={event => { setCoverSearch(event.target.value); setCoverOffset(0) }} placeholder="Search title, artist, album, or path" className="min-w-[220px] flex-1 rounded border border-white/15 bg-black/30 px-3 py-2 text-xs text-white" />
          <button type="button" onClick={() => loadCoverCandidates()} disabled={coverLoading} className="rounded border border-white/15 px-3 py-2 text-xs text-white disabled:opacity-40">Refresh</button>
        </div>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-white/50"><span>{coverTotal} track(s) · {coverCandidates.filter(item => item.isCover).length} marked as covers on this page</span><label className="flex items-center gap-2 text-white/65"><input type="checkbox" checked={displayVerifiedCoverReleases} onChange={event => { setCoverOffset(0); setDisplayVerifiedCoverReleases(event.target.checked) }} /> Display Verified Releases</label><span>{coverLoading ? 'Loading…' : 'Review and curate cover relationships'}</span></div>
      {coverLoading ? <p className="py-8 text-center text-sm text-white/50">Loading cover-song candidates…</p> : coverCandidates.length === 0 ? <p className="py-8 text-center text-sm text-white/50">No tracks matched this cover review search.</p> : coverCandidates.map(candidate => {
        const draft = coverDrafts[candidate.trackId] || {}
        const review = coverReviews[candidate.trackId]
        const matched = review?.tracks?.[0]
        const coveringArtist = candidate.mainArtist || candidate.artistCredit || 'Unknown performing artist'
        return <div key={candidate.trackId} className="space-y-3 rounded-lg border border-white/10 p-3">
          <div className="flex flex-wrap items-start justify-between gap-2">
            <div className="min-w-0"><div className="text-sm font-semibold text-white">{candidate.title}</div><div className="mt-1 text-xs text-white/65">Cover artist: {candidate.artistCredit || coveringArtist}</div><div className="mt-1 break-all text-[10px] text-white/35">{candidate.relativePath}</div></div>
            <div className="flex flex-wrap items-center gap-2"><span className={candidate.isCover ? 'rounded-full bg-emerald-300/10 px-2 py-1 text-[10px] text-emerald-100' : 'rounded-full bg-white/5 px-2 py-1 text-[10px] text-white/55'}>{candidate.isCover ? 'Marked as cover' : 'Not marked as cover'}</span>{candidate.isCover && <span className="text-[10px] text-white/55">Release: {candidate.verification || 'unverified'}</span>}</div>
          </div>
          {!candidate.isCover ? <div className="flex flex-wrap items-center justify-between gap-2 border-t border-white/10 pt-3">
            <span className="text-[10px] text-white/45">The cover artist is taken from the downloaded track. Original-song details will be populated by MusicBrainz release verification.</span>
            <button type="button" onClick={() => previewCoverSong(candidate)} disabled={busy || reviewBusy || proposals.length > 0 || appliedIds.length > 0 || !candidate.fileHash} className="rounded border border-emerald-300/30 px-3 py-2 text-xs text-emerald-100 disabled:opacity-40">Mark as cover</button>
          </div> : <div className="space-y-2 rounded border border-white/10 bg-black/20 p-3">
            <div className="text-xs font-semibold text-white/75">Verify original-song release</div>
            <p className="text-[10px] text-white/45">Enter the MusicBrainz release for the original song. Explo matches the displayed title against that release, records the original artist separately, and keeps the performing cover artist as the track artist.</p>
            <div className="grid gap-2 md:grid-cols-[1fr_auto]">
              <label className="block text-xs text-white/70">MusicBrainz release UUID
                <input value={draft.releaseId || ''} onChange={event => updateCoverDraft(candidate.trackId,'releaseId',event.target.value)} className="mt-1 w-full rounded border border-white/15 bg-black/30 px-3 py-2 text-xs text-white" placeholder="Original-song release UUID" />
              </label>
              <button type="button" onClick={() => reviewCoverRelease(candidate)} disabled={!!coverBusy[candidate.trackId] || busy} className="self-end rounded border border-white/15 px-3 py-2 text-xs text-white disabled:opacity-40">{coverBusy[candidate.trackId] ? 'Reviewing…' : 'Review release'}</button>
            </div>
            {review && <div className="space-y-2 rounded border border-white/10 bg-white/[0.02] p-2 text-xs text-white/70">
              <div className="font-semibold text-white">{review.releaseTitle}</div>
              <div>{review.releaseArtistCredit} · {review.releaseType || 'Release type unavailable'} · {review.releaseDate || 'Release date unavailable'}</div>
              <div className="rounded bg-black/20 p-2"><div className="font-semibold text-white/80">Matched original song</div><div>{matched?.releaseTrackTitle || 'No title match'} — {matched?.releaseArtistCredit || 'No original artist credit'}</div><div className="mt-1 text-[10px] text-white/45">Match: {matched?.matchedBy || '—'} · Stable file snapshot: {matched?.fileSnapshotStatus || '—'}</div></div>
              <div className="text-[10px] text-white/45">The release review must identify exactly one original-song track and confirm that the local cover file has not changed since review.</div>
              <button type="button" onClick={() => confirmCoverRelease(candidate)} disabled={!review.eligible || !matched?.matched || !!coverBusy[candidate.trackId] || busy || proposals.length > 0 || appliedIds.length > 0} className="rounded border border-emerald-300/30 px-3 py-2 text-xs text-emerald-100 disabled:opacity-40">Confirm release and prepare metadata</button>
            </div>}
            <div className="text-[10px] text-white/45">Latest decision: {candidate.verification || 'unverified'} {candidate.verifiedReleaseId ? '· ' + candidate.verifiedReleaseId : ''}</div>
          </div>}
        </div>
      })}
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-white/55">
        <span>Showing {coverCandidates.length} of {coverTotal}</span>
        <div className="flex gap-2"><button type="button" onClick={() => setCoverOffset(value => Math.max(0,value-PAGE_SIZE))} disabled={coverOffset===0 || coverLoading} className="rounded border border-white/15 px-3 py-2 disabled:opacity-40">Previous</button><button type="button" onClick={() => setCoverOffset(value => value+PAGE_SIZE)} disabled={coverOffset+coverCandidates.length>=coverTotal || coverLoading} className="rounded border border-white/15 px-3 py-2 disabled:opacity-40">Next</button></div>
      </div>
    </div>}
  </section>
}
