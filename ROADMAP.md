## 2026-12-30 — Covers table must not scroll horizontally

User explicitly rejects any horizontal scrolling in the Covers list. A reduced `min-width` was insufficient because the table still had a 900px minimum and an `overflow-x-auto` wrapper.

Implemented:
- Removed the minimum table width and horizontal-scroll wrapper.
- Set the table to `w-full table-fixed` with proportional five-column widths.
- Changed the wrapper to `w-full max-w-full overflow-hidden`.
- Reduced cell padding and enabled wrapping for titles, artist credits, IDs, paths, and action labels; the action button can wrap instead of forcing the row wider.

Commit: `ef90f319ac966bcfc79224536ce8eb7d64b165a3`.

Acceptance: At the user's viewport, the Covers list must have no horizontal scrollbar and no clipped content. The entire action button must remain visible within the Partition / path column; long path/ID text must wrap. Check expanded editor width as well.

---

## 2026-12-30 — Covers action moved inside Partition / path cell

User reports that the rightmost Action column pushes the **Mark as cover** button partly outside the visible table, forcing horizontal scrolling to see the complete row. The intended layout is to keep the full entry visible without needing to scroll just to reach its action.

Implemented in `src/web/frontend/src/components/Covers.jsx`:
- Removed the separate rightmost Action column.
- Moved **Mark as cover / Edit cover** and **Retry save** into the bottom of the existing Partition / path cell, directly beneath the partition and file path.
- Reduced the table minimum width from 980px to 900px.
- Updated the expanded editor row colspan to match the five-column table.

Commit: `075ae5c5d5304aae084678b08c2583bfb7d08fbd`.

Validation: verify at the user's viewport that the complete path cell and button are visible without horizontal scrolling; also verify the expanded editor spans all five columns. CI/runtime validation pending. Do not publish a test image until checks pass.

---

## 2026-12-29 — Final Covers visibility rule clarified and corrected

User clarified the exact intended behavior:
- The Covers page must **never** show releases already verified through ordinary Release Classification, regardless of the Covers checkbox.
- By default, show only unverified cover candidates.
- When **Display Verified Releases** is checked, additionally show only cover-specific verified covers.
- Ordinary verified album/track ledger entries must never qualify as verified covers, and must never be reintroduced by an exception for an overlapping/stale cover-verification row.

Corrected the candidate SQL to make ordinary verified album/track exclusions unconditional, then leave the checkbox to control only cover-specific verification visibility.

Commit: `5e9aadaceb6ca6fa9073535f704a1b5a1b3b6dc8`.

Acceptance matrix:
1. Ordinary verified release, checkbox off → excluded.
2. Ordinary verified release, checkbox on → still excluded.
3. Unverified cover candidate, checkbox off → shown.
4. Unverified cover candidate, checkbox on → shown.
5. Cover-specific verified cover, checkbox off → hidden.
6. Cover-specific verified cover, checkbox on → shown.
7. Stale/overlapping cover relation on an ordinary verified release → ordinary verified release remains excluded.

CI and runtime catalogue validation remain pending. Do not publish a test image or reindex until the matrix passes.

---

## 2026-12-29 — Exclude ordinary Release Classification decisions from Covers

User clarification: the unwanted rows shown by **Display Verified Releases** are tracks/releases that were verified in the regular Release Classification window. Those must not appear in Covers merely because the Covers checkbox is enabled.

Implemented in `src/web/backend/catalog/cover_song_repair.go`:
- Added an independent exclusion for ordinary verified album decisions in `music_album_release_verifications`.
- Also excludes durable ordinary verified album and track decisions in `music_verified_album_releases`.
- A track is exempt from those ordinary-verification exclusions only when the exact track has a cover-specific verified decision in `music_cover_song_verifications` through its cover relationship.
- The existing Covers checkbox continues to control visibility of cover-specific verified decisions; ordinary release verification alone can never qualify a row as a verified cover.

Commit: `19b7aea5b3c466d2b759147e40246ae053e67769`.

Validation still required: run the full PR CI and test against a catalogue containing (1) an ordinary verified album, (2) an ordinary verified single, (3) an unverified cover candidate, and (4) a cover-specific verified track. Confirm cases 1 and 2 stay out of Covers regardless of checkbox state, case 3 remains available for cover curation, and case 4 appears only when Display Verified Releases is enabled. No image published and no live catalogue/reindex/production changes.

---

## 2026-12-29 — Covers ID prefill and action alignment implementation (CI pending)

Implemented on the independent Covers branch:
- Candidate responses now expose the existing track-level MusicBrainz recording UUID and release UUID, in addition to cover-original and verified-ledger identifiers. The editor prefills the recording field from the stored original recording ID when present, otherwise the track's existing recording ID; it prefills the release field from the verified release ID when present, otherwise the track's existing MusicBrainz album/release ID.
- Moved **Mark as cover / Edit cover** out of the track/artist information cell into a dedicated right-aligned Action column. The expanded editor spans the new column as well.
- Preserved the editor's existing draft-once behavior so refreshing the queue does not replace values the user has already started editing.

Commit sequence:
- Backend candidate ID fields: `fa67cebd56d7cce5d3228f4de2309740e5569ef2`
- Frontend ID prefill and right-aligned action: `bd4e9f04daac634c377706a44226c7cd6e375eb2`

**Still open:** user reports that Display Verified Releases remains ineffective. The independent endpoint's complete verification-ledger and historical-relation lookup must be reproduced against existing verified covers and tested end-to-end; the previous checkbox/ordering changes are not accepted as a fix merely because the request includes `includeVerified=true`. No test image has been published from these commits, and no CI run is currently visible for the new commit. Do not deploy or reindex.

---

## 2026-12-29 — Covers verified visibility, existing ID prefill, and row action alignment (new runtime feedback)

Latest user test of Repair → Album Repair → Covers reports that **Display Verified Releases still does not work as intended**. The previously attempted relation-ledger lookup corrections must not be considered resolved: the actual verified cover records still need to appear when the checkbox is enabled.

Required follow-up on the independent Covers workflow:
- Trace the full candidate query and pagination/filter path, including the independent Covers API introduced in PR #67. Enabling the checkbox must retrieve every eligible previously verified cover record, including legacy records and records whose durable verification is associated through historical relation rows. Do not rely only on the current page, a stale track pointer, or a single selected relation row. Keep verified entries hidden by default and preserve the latest-decision semantics.
- Automatically initialize the MusicBrainz recording UUID and release UUID editor fields from existing track metadata when the editor is opened. Use the existing recording ID and release ID already stored on the track/cover metadata; do not require the user to re-enter identifiers that are present. Preserve an in-progress user edit across queue refreshes and do not overwrite a manually edited value with a later server response. Keep both fields editable.
- Move the **Mark as cover** action to the far right edge of the track row, aligned with the row's right boundary and vertically centered. Keep title, artwork and artist information grouped on the left; do not place the action beneath the artist name.

Acceptance tests:
- Verified cover appears when Display Verified Releases is enabled and is hidden when disabled, including verification linked to a historical relation ID and more than one page of unverified candidates.
- Existing recording and release IDs prepopulate their respective inputs; missing IDs remain blank; editing either field is not lost on refresh/re-render.
- Mark as cover is right-aligned on wide and narrow layouts without shifting the track metadata or overlapping the path/details.
- Run full Go tests, lint, frontend build, Docker build and ZimaOS Compose validation. Publish only to the stable test tag after CI succeeds; then validate against the user's ZimaOS test instance.

No reindex, production deployment, media-tag write, file move, or catalogue mutation is authorized as part of this follow-up. Keep the existing verification/reindex blockers in force.

---

## 2026-12-28 — Independent Covers workflow rebuild (implementation in progress)

The replacement Covers panel is now a separate frontend component (`Covers.jsx`) with independent React state and its own API request functions. The old panel is no longer rendered. The replacement uses the Release Classification-style table layout, embedded artwork, filter, verified-release toggle, pagination, status and per-track expandable editor.

### Implemented on the isolated branch
- Added dedicated cover identity tags to the metadata repair tag allowlist and read-back validation: `EXPLO_IS_COVER`, `EXPLO_COVER_TITLE`, `EXPLO_COVER_ARTIST`, and `EXPLO_COVER_ORIGINAL_RELEASE_ID`.
- Ordinary metadata proposals now detect existing cover markers (including the legacy approved-cover marker) and strip attempts to replace the cover's TITLE/ARTIST/album-artist identity. Original MusicBrainz release identifiers can still be refreshed.
- Cover proposals must supply a consistent cover marker, display title and cover artist; the TITLE and ARTIST tags must match the dedicated cover identity tags.
- Added a cover-specific accepted-filename path: only an explicitly cover-marking proposal renames the file, using the user-selected cover title and cover artist. It uses a no-overwrite hard-link/unlink operation and rejects destination collisions. Rename occurs only when the user chooses Keep changes; Restore remains available before that point.
- Added an optional recording UUID override to track-scoped MusicBrainz release review. Covers can use the user-entered recording UUID to match the original recording on the selected release.
- Added independent Covers API functions and a new expandable editor with cover artist, displayed cover title, recording UUID and release UUID. It requires a unique recording match and a stable file snapshot before preparing metadata.
- Cover metadata preview writes the original recording/release identifiers and original title/artist separately from the cover title/artist. Catalogue relationship persistence is a separate retryable step after the file metadata is kept.
- The file metadata also retains the original MusicBrainz release title, release artist credit and ordered release-artist UUIDs in dedicated cover-original-release tags, keeping those distinct from the cover's album grouping and performer.
- The cover relation transaction also synchronizes the original recording/release UUIDs into the track catalogue identity. Ordinary Release Classification review now automatically reads the cover-original title and recording UUID for marked covers and uses recording-ID-first matching while retaining the ordinary verification mode; this lets it reverify the original work without invoking the independent Covers save path.
- When editing an already marked cover, the relation save preserves the existing cover-performance recording ID separately instead of mistaking the newly synchronized original recording ID for the cover's own recording.
- Marked covers are forced through track-scoped re-verification even when the original MusicBrainz release is an EP or Album; this avoids trying to match an entire unrelated local album to a single cover track.
- Ordinary release verification is also prevented from renaming a marked cover based on the original work's romanised title. Only an explicit cover-edit proposal can rename a cover file; a regression test exercises the normal verification path and confirms the existing cover filename remains.
- Added focused tests for recording-ID-first release matching and UTF-8-safe cover filename sanitization/truncation. The first CI pass for the additional release-level tags caught duplicate read-back switch cases; removed the duplicate entries and reran validation on #2570.
- After the cover file is accepted and renamed, the dedicated relation-save handler now validates the exact derived filename, hashes the renamed file, checks catalogue path ownership, and atomically updates the existing track row's relative path and file hash together with the cover relation. The same transaction stores the verified cover-release decision from the server-held review session; relation IDs cannot be reassigned to another track, and a committed save can be retried idempotently.

- Removed the retired Covers panel markup, legacy cover state, handlers, loader and API wiring from Album Repair. The tab now mounts only the independent Covers component; it owns its own candidate loading and interactions.
- Also removed the former separate cover-verification API wrapper, backend route and handler. The independent relation-save transaction now validates the server-held MusicBrainz review session and records the verified decision together with the cover relation and renamed catalogue path.
- CI run #2551 passed Go tests, Go lint, frontend build, Docker build and ZimaOS Compose validation at commit 3b8362e20f059e182cf564581ae8b53d5754df2b. This run predates the final legacy-code cleanup; rerun #2555 is validating the cleaned component integration. No image-publish job ran or stable test image was changed.
### Still required before this is ready
- Add an integration test for the cover relation transaction and the automatic cover-aware Release Classification review query. Unit coverage now includes recording-ID-first matching, UTF-8-safe filename generation, metadata tag read-back, filename collision/rollback and preserving a marked cover's filename during ordinary re-verification.
- CI runs #2586 and #2587 passed Go tests, Go lint, frontend build, Docker build and ZimaOS Compose validation with the new cover-aware track-scoped re-verification. Runs #2594 and #2595 passed all required checks with the filename-preservation and cover-performance identity safeguards. Run #2596 also passed all required checks after the final null-safe handling of the stored cover-performance recording ID.
- Validate one end-to-end cover in the stable test image after publication: confirm the selected title/artist tags, original track and release metadata, filename, cover marker, verification ledger row, standard MusicBrainz IDs and updated catalogue path/hash.
- Confirm a normal catalogue scan keeps the updated track attached to the same catalogue identity and does not create a duplicate. Do not run a catalogue reindex.
- No stable test image has been published for this work; all publish jobs have been skipped.


## 2026-12-28 — Cover verified-release lookup fallback and PSYCHO album-owner conflict (validation pending)

Latest ZimaOS test reports:
- Folder Structure Repair still refuses the PSYCHO move because the destination album directory `curated/Hakos Baelz/Pandæmonium` is physically present and claimed by catalogue album 19. This is a different condition from an absent stale directory. The refusal is currently the correct file-integrity safeguard; do not tombstone album 19 or bypass the path check while the directory exists. The remaining defect is that the scan presents a move that cannot pass catalogue ownership preflight. Investigate the two album identities and add a safe duplicate-album reconciliation path only after proving their metadata/relationships are compatible. No files moved.
- Covers → Display Verified Releases still fails to expose the expected verified entries. The queue's relation lookup preferred any non-empty `music_tracks.cover_relation_id` even if that ID no longer resolved to a durable relation row, preventing fallback by `source_track_id`. Updated the lookup to prefer a valid exact relation ID, otherwise recover the latest durable relation by source track, and resolve the verification ledger through that recovered relation ID.

Validation:
- Cover relation lookup correction committed as `40b2d2447015d7fb65b492ea775958daf6c3cbd9`; CI and test-image publication pending.
- Keep the stable test image tag: `ghcr.io/t9511891-star/explo:test-image`.
- Do not reindex, delete catalogue rows, or move media while investigating the PSYCHO album-owner conflict.

---

## 2026-12-28 — Folder repair cyclic-payload guard and stale album preflight correction (validation pending)

User reported that applying the single PSYCHO move operation displayed the browser error **"cyclic object value"**.

Investigation and correction:
- The folder-repair apply API now validates the plan ID and every selected operation ID as 32-character hexadecimal strings before building/serializing the request. This prevents malformed or circular UI state from reaching `JSON.stringify` and replaces the opaque browser exception with a safe rescan/reselect diagnostic. The request payload is rebuilt from validated primitive values only.
- Removed a duplicated stale-album query-error check in the backend. The preceding `if / else if` already handles query errors; the extra check incorrectly treated a successfully found-and-reconciled stale album owner (`err == nil`) as a database preflight failure. The exact-absent-path, no-live-tracks, explicit-confirmation, tombstone-retention and rollback safeguards remain unchanged.

Status:
- No media files were moved and no catalogue reindex was run during this code change.
- CI, Go tests/lint, frontend build, Docker build and ZimaOS Compose validation are pending on the PR branch.
- PSYCHO remains unverified until the test image is deployed and the selected move succeeds without weakening collision checks.

---

## 2026-12-28 — Cover verified-release queue linkage correction (validation pending)

User reported that Album Repair → Covers → **Display Verified Releases** did not reveal the expected verified entries.

Root cause in the queue implementation: verified status was looked up only through `music_tracks.cover_relation_id`. The durable relationship is separately persisted in `music_cover_song_relations`, so relying exclusively on the rebuildable track-row field could fail to associate an existing verified-release ledger entry with its cover track.

Correction on `feature/cover-release-review-and-psycho-reconciliation`:
- Resolve the durable cover relationship by the track's relation ID, with a fallback lookup by `source_track_id`; choose one latest relation to avoid duplicate queue rows.
- Resolve the latest verification by that durable relation ID and return an explicit `verified` boolean and release ID to the frontend.
- Make the verified-release checkbox filter against the resolved ledger decision, not an unlinked text/status inference.
- Show a distinct **Verified original-song release** state on the cover entry when the ledger decision is verified.
- Keep unmarked tracks available for the initial **Mark as cover** workflow and keep verified cover entries hidden until the checkbox is enabled.

No existing verification records were modified, no media files were changed, and no catalogue reindex was run. CI validation and test-image publication are pending.

---

## 2026-12-28 — Cover release review redesign and PSYCHO folder-repair confirmation (in progress)

Latest user runtime feedback:
- The PSYCHO track still cannot be moved. The prior catalogue-scan refresh did not resolve the move failure; do not mark this fixed until the exact preflight condition is reproduced and the live move succeeds.
- Covers should follow a two-stage workflow: mark a downloaded recording as a cover, then verify the original-song release to populate the original title/artist/recording metadata. The local performing artist must remain the cover artist.
- Replace the four manual original-song fields with only the displayed track title, cover artist, and MusicBrainz release input/review flow.
- Add a **Display Verified Releases** checkbox to Covers, with the same default-hidden verified behavior as the other Album Repair submenus.

Implementation on `feature/cover-release-review-and-psycho-reconciliation`:
- Added a Covers queue filter that hides verified cover releases by default and exposes them when **Display Verified Releases** is checked.
- Added a cover-aware mode to the existing MusicBrainz release-review pipeline. It matches the original song by recording ID first, then by a unique normalized title (using track position only to disambiguate duplicate titles); it deliberately does not compare the original artist against the local cover performer.
- Cover release verification now requires the current server-issued review token, a unique original-song match, and a stable live file snapshot. The durable cover verification ledger stores the complete MusicBrainz review evidence.
- Simplified the Covers UI to **Mark as cover** followed by a MusicBrainz release UUID review. After confirmation, the original song title, artist credit, artist IDs and recording ID are prepared for the existing rollback-protected metadata preview/apply/Keep flow. The performing artist remains the actual track artist and the album remains `Covers - Covering artist`.
- Removed the manual original title/artist/artist-ID/recording-ID inputs and manual free-text verification evidence workflow.
- Found a separate Folder Structure Repair UI gap: the backend already requires explicit confirmation before retiring an absent stale album-path owner as a missing tombstone, but the frontend never handled that confirmation response or sent the confirmation flag. Added a confirmation panel that explains the exact catalogue-only change and retries the selected move only after the user explicitly confirms. It does not delete media or overwrite a destination.
- The PSYCHO stale track-path reconciliation remains guarded by exact relative-path equality and an `Lstat` proof that the destination is absent. If the live move still fails after this confirmation path is deployed, capture the exact displayed error and server log context; do not bypass the collision guard.

Validation on commit `a6be0f00f2fe0fd224d6f6d4f225cf27c4d3b768`: Go tests passed, Go lint passed, Docker build (including frontend production bundle) passed, and ZimaOS multi-user Compose validation passed. The dedicated cover-release test-image publication is in progress. No production files were moved, no catalogue reindex was run, and no existing verified-release decisions were changed. Runtime acceptance must include the PSYCHO move, cover marking, original-song release review, metadata Keep/Restore, and verified-cover filter behavior.

---

## 2026-12-28 — Playlist match retrieval and repair scan freshness follow-up (in progress)

User runtime feedback:
- `tuki. - HYURIRAPAPPA (Live)` by `tuki.(17)` still did not appear as a possible match for the existing `tuki.` catalogue entry. The previous comparison-level qualifier handling was insufficient because SQL candidate retrieval could filter the track out before similarity scoring.
- Rename the `Allow Cover Downloads` checkbox to **Allow Downloading All Songs** in both locations. This is a label-only change; preserve the current state and download/confirmation behavior.
- Both **Scan library integrity** in Repair → Metadata Repair and **Scan Album Repair** in Repair → Album Repair must first run and await a fresh Music Management → Music Management library scan. This refreshes filesystem-derived catalogue paths before the repair audit, helping stale entries such as the remaining PSYCHO entry reconcile against current folder contents.

Implementation on `feature/repair-scan-refresh-and-playlist-matching`:
- Strip trailing numeric artist qualifiers such as `(17)` before SQL candidate retrieval as well as comparison scoring. This lets artist identity retrieve a candidate even when the playlist title's cross-script romanisation cannot be found by a raw SQL title comparison and duration is unavailable.
- Add a regression test for the normalized candidate-lookup artist identity.
- Change the checkbox label in both UI locations only; no download logic or default selection behavior is changed.
- Add a shared frontend helper that starts the Music Management catalogue scan, waits for an already-running scan when necessary, and waits for completion before the Metadata Repair integrity scan or Album Repair diagnostic scan begins.
- The prerequisite catalogue scan is read-only with respect to media files and user verification decisions; it refreshes the catalogue from the existing filesystem. The repair audits themselves remain non-destructive.

Validation and runtime acceptance are pending. Do not reindex, modify media tags, move/delete files, or change verified-release decisions as part of this follow-up. In particular, the PSYCHO stale-entry resolution must be confirmed against the user's live folder contents after deployment; starting a fresh catalogue scan is not itself proof that the stale row has been resolved.

---

## 2026-12-27 — Playlist duplicate follow-up: kana-only tags and artist suffixes (in progress)

Further real-playlist testing shows Otonoke is now treated as a possible match (unchecked by default), but Kekka Orai and tuki. — HYURIRAPAPPA (Live) can still appear as selectable even when already present in the library.

- Root cause found: kana/romanisation detection was being calculated, but it did not contribute to title similarity when the local file lacked a romanised/original title tag. In addition, artist matching compared normalized text only and did not equate kana artist credits with their romanised form.
- Added deterministic kana/romanisation title identity even when no alternate title metadata tag exists. It remains marked as a guarded cross-script match, requiring a strong artist identity and compatible version markers before automatic duplicate exclusion.
- Added comparison-only handling for trailing numeric artist qualifiers such as `tuki.(17)`, so they can match the canonical artist `tuki.` without changing stored metadata.
- Added regression cases for kana-only Kekka Orai/Kocchi no Kento tags and HYURIRAPAPPA (Live)/tuki.(17).
- **Not yet validated:** CI is running; runtime behavior still needs checking with the user's full playlist. The Live marker safeguard remains in place: a live/non-live mismatch must not be silently treated as the same recording.

No metadata tags, audio files, or catalogue rows are modified by matching. No reindex, production deployment, or merge.

---

## 2026-12-27 — Japanese cross-script playlist duplicate detection (in progress)

Runtime testing of the combined playlist test image found that Japanese-title tracks can still slip through duplicate detection, including **Kekka Orai / けっかおーらい — Kocchi no Kento / こっちのけんと** and **Otonoke / オトノケ — Creepy Nuts**.

- Root cause: the matcher depended on romanised title tags already existing in the catalogue. It did not reliably compare kana-only titles with romanised playlist titles, nor romanised artist credits with kana-only catalogue artist names. Candidate retrieval could also exclude a cross-script match before similarity scoring.
- Added comparison-only hiragana/katakana romanisation, including small-tsu consonant doubling, digraphs, long-vowel variants, and kana segments embedded in mixed-script titles. Kanji readings are not guessed.
- Artist comparison now checks kana/romanised equivalents. Candidate retrieval also includes duration-ranked candidates so cross-script pairs can reach the matcher.
- A high-confidence deterministic kana/romanisation match can be marked **Already downloaded** only when version markers agree. Other translated, original, or full-YouTube-title aliases remain **Possible matches** for manual review.
- Regression tests cover Kekka Orai, Kocchi no Kento, Otonoke, mixed-script Otonoke titles, and katakana digraph/small-tsu handling.

**Safety and status:** matching is read-only; it does not rewrite tags, audio files, or catalogue rows. CI and test-image publication are running on the existing PR #63 branch. No ZimaOS deployment, reindex, production image, or PR merge has been performed. Runtime acceptance with the user's full playlist remains required.

---

## 2026-12-27 — Verified-release repair filtering and independent artist-credit review (in progress)

User feedback from the current Metadata Repair / Album Repair test pass:

### Artist-credit review

- Review track primary artist, album artist, and each secondary contributor tag independently. Primary and album artist MusicBrainz research now has separate explicit controls; suggestions are read-only and are copied into the editor only after the user chooses a candidate. No MusicBrainz result is automatically applied.
- Secondary contributor fields (composer, performer, conductor, lyricist, arranger, remixer, producer, engineer, writer, orchestra, ensemble, soloist, and related tags) remain individually editable. The UI explains that they are independent manual credits, not auto-filled from MusicBrainz.
- All changes continue through the existing proposal lifecycle: preview field-by-field, apply only after a verified backup, then explicitly accept or restore. No direct tag writes are introduced.

### Verified releases and repair scans

- The library Metadata Repair integrity scan excludes verified album releases and verified single-track releases from artist-credit findings by default. A Display Verified Releases checkbox reruns the scan with verified entries included when explicitly requested.
- Album Repair diagnostic scan continues to report verification/revalidation/reconciliation state, but it no longer reports missing primary-artist or album-artist metadata for rows sourced from the verified-release ledger. Verified singles such as Aimai, BALALAIKA, and BLUE MOON should no longer appear as ordinary missing-album-artist findings.
- Album Metadata Review now has its own Display Verified Releases checkbox. By default, verified albums are hidden; when checked, the query includes all non-Single catalogue albums with live tracks, including otherwise-complete verified albums. Durable verified-release ledger entries are included in status and release-ID resolution.
- Album Metadata Review is a catalogue consistency/release-review queue, not a raw folder inventory: it groups catalogue album identities by normalized title and album-artist identity and is intended to expose release metadata gaps and alternate identities. The verified toggle makes verified catalogue albums visible; it does not fabricate catalogue entries for files that have not been indexed.

### Possible download matches

- YouTube Music playlist entries flagged as possible library matches are no longer preselected on initial load or by Select All. They remain individually selectable, and Deselect All clears every selection. Already-downloaded tracks remain disabled.

Status: implementation is in progress on a branch stacked on PR #62. Full Go tests, lint, frontend build, Docker build, ZimaOS Compose validation, and test-image publication are still required. Live runtime acceptance is also required. No reindex, production deployment, or direct file/database cleanup is part of this work.

## 2026-12-27 — Verified-release repair filtering and independent artist-credit review (in progress)

User feedback from the current Metadata Repair / Album Repair test pass:

### Artist-credit review

- Review track primary artist, album artist, and each secondary contributor tag independently. Primary and album artist MusicBrainz research have separate explicit controls; suggestions are read-only and are copied into the editor only after the user chooses a candidate. No MusicBrainz result is automatically applied.
- Secondary contributor fields (composer, performer, conductor, lyricist, arranger, remixer, producer, engineer, writer, orchestra, ensemble, soloist, and related tags) remain individually editable and independent of MusicBrainz suggestions.
- All changes continue through the existing proposal lifecycle: preview field-by-field, apply only after a verified backup, then explicitly accept or restore. No direct tag writes are introduced.

### Verified releases and repair placement

- The general Metadata Repair integrity scan excludes verified album releases and verified single-track releases from routine artist-credit findings by default. It has no Display Verified Releases toggle; verified-release visibility controls belong in Repair → Album Repair.
- Album Repair diagnostic scans continue to report verification/revalidation/reconciliation state, but do not report missing primary-artist or album-artist metadata for rows sourced from the verified-release ledger. Verified singles such as Aimai, BALALAIKA, and BLUE MOON must not reappear as ordinary missing-album-artist findings.
- Release Classification retains its own independent Display Verified Releases checkbox.
- Verified Metadata Repair now has a separate Display Verified Releases checkbox. Consistent verified records are hidden by default; revalidation/reconciliation findings remain visible. Enabling the checkbox includes consistent verified records.
- Album Metadata Review has a third, independent Display Verified Releases checkbox. Its default query includes every non-verified non-Single catalogue album with live tracks, even when all metadata fields are complete; it hides verified albums. Enabling the checkbox includes all eligible verified catalogue albums too. This complete-nonverified behavior was already present and is preserved.
- Album Metadata Review is a catalogue consistency/release-review queue, not a raw folder inventory. It groups catalogue album identities by normalized title and album-artist identity and does not fabricate entries for files that have not been indexed.

### YouTube Music playlist matching

- Possible-match selection behavior is already correct and must remain unchanged: possible matches are unchecked on initial load and by Select All, but remain manually selectable. Deselect All clears selection; already-downloaded tracks remain disabled.
- Partial matching now compares the YouTube track title and the full title supplied by YouTube against each catalogue track's main, original, translated, and romanised title tags.
- A match that depends on a translated/romanised/original/full-YouTube title remains a Possible match for user review; it is not silently promoted to Already downloaded. Existing high-confidence primary-title matching and version-marker safeguards remain intact.
- Exact title + artist matching remains the first pass, and playlist downloads continue through the existing enrichment/retry pipeline.

### Explicit exclusions

- Do not change the album-verification flow; the user confirmed it now works as intended.
- Do not change the playlist possible-match selection behavior; the user confirmed it now works as intended.
- No reindex, production deployment, manual catalogue cleanup, or destructive media operation is part of this work.

Status: implementation updates are committed to the open PR #63 branch. The current PR-head checks passed before these follow-up changes; the new commits require a fresh full CI run and test-image publication. Live ZimaOS runtime acceptance remains required.

---

## 2026-12-27 — Playlist duplicate matching and stale folder-path owner follow-up (in progress)

User runtime-tested the combined playlist/folder-repair image and reported two gaps:

### Folder Structure Repair — stale PSYCHO path owner

- The attempted curated/Hakos Baelz/Pandæmonium/PSYCHO-Hakos_Baelz.mp3 move still fails because catalogue track 19 claims the exact destination path, but the prior implementation's content-hash proof rejects the row.
- The user confirmed the Pandæmonium folder is empty. The path claim itself is stale when the exact, safely resolved destination is physically absent; metadata-only edits and older catalogue snapshots can make stored file hashes differ even though the row's recorded path is no longer present.
- Updated reconciliation to retire only a row whose recorded relative path exactly equals the planned destination and whose resolved destination returns ENOENT. The row is retained as a __stale_catalogue__/track-<id> missing tombstone, preserving playlist/artist relationships; no catalogue row or media file is deleted. Existing transaction, row locks, path containment, no-overwrite checks, and filesystem rollback remain.
- The destination must be physically absent. Existing files, permission/I/O errors, path mismatch, and path resolution failures remain hard blocks.
- Added predicate tests for exact absent path and all blocked conditions. Still required: MariaDB-backed handler/relationship-preservation coverage and a live test move on the ZimaOS test instance.

### YouTube Music playlist — broaden existing-track recognition

- User reports that some tracks already present in the library are not flagged because playlist title/artist text differs from local tags (for example, artist prefixes, punctuation, and alternate title formatting). Exact title + artist matching alone is too strict.
- Keep exact matching as the first pass, then run the existing ranked similar-track matcher for unmatched entries. High-confidence matches are automatically marked Already downloaded only when version markers (Live, Remix, Acoustic, Instrumental, etc.) agree. This avoids silently suppressing a distinct live/remix recording just because its base title is similar.
- Medium-confidence or version-conflicting candidates remain selectable and are shown as Possible match, including the matching library title/artist, so the user can decide.
- Recheck duplicate status at submission using the same playlist preview path. Selected tracks still flow through the existing enrichment/retry pipeline.
- Added tests for version-marker compatibility. Still required: tests covering the actual fuzzy catalogue lookup and live acceptance with the user's playlist, including Saitei Kaiwai, HYURIRAPAPPA (Live), Bully, DEMON'S SHOT, Gambling, Kekka Orai, and IRIS OUT.

Status: follow-up implementation in progress; no production image, reindex, manual database cleanup, or destructive media operation. Keep the existing catalogue and files intact until the updated test image passes CI and both runtime cases are accepted.

---

## 2026-12-27 — PSYCHO folder-repair ownership reconciliation and YouTube Music playlist downloads (in progress)

This combined work is being developed on `feature/ytmusic-playlist-download-and-folder-repair-reconciliation`, based on the latest open Singles work (PR #54 head, including PR #53). Both changes must pass the same integrated Go tests, lint, Docker build and ZimaOS Compose validation before a combined test image is published.

### PSYCHO / Pandæmonium folder-repair failure

- The reported destination is `curated/Hakos Baelz/Pandæmonium/PSYCHO-Hakos_Baelz.mp3`. The user confirmed the `Pandæmonium` folder is empty, so the existing physical destination-file collision is not the cause.
- The current preflight rejected any catalogue row with the destination `path_hash`, even when that row represented a stale path and the actual destination file no longer existed.
- **Implementation in progress:** a stale owner is eligible for reconciliation only when its recorded relative path exactly equals the planned destination, its stored SHA-256 file hash matches both the live source catalogue hash and the current source-file snapshot, and an `Lstat` check proves the destination file is absent. The old catalogue row is retained as a missing tombstone with a deterministic non-file path/hash; it is not deleted, so playlist and artist relationships are preserved. The transaction still locks rows before moving files and the existing filesystem rollback remains mandatory.
- If any identity/hash/path proof fails, or destination inspection returns anything other than “not found”, the move remains blocked. Never bypass a live collision, delete the MP3, manually delete catalogue records, or use a full reindex as a workaround.
- Added predicate tests for exact identity/hash proof, changed source bytes, existing destination, and failed destination inspection. **Still required:** MariaDB-backed handler coverage for retiring a stale owner and preserving its relationships; run Go tests/lint and validate the exact PSYCHO move in the test deployment.

### YouTube Music playlist downloader

- Extend the existing **Download from URL** section with a playlist preview action while retaining the individual-video workflow.
- Resolve and display the playlist entries with title, artist, duration and artwork where available. Entries without a usable video ID/title/artist remain visible but cannot be selected for download.
- Provide per-track checkboxes plus **Select all** and **Deselect all**. Already-downloaded tracks are identified and excluded from the initial selection.
- Duplicate detection uses exact normalized title + primary-artist identity against the tenant catalogue across both `curated/` and `non-curated/`; it is checked again when the selected playlist is submitted. The existing CLI download path retains its own runtime duplicate checks.
- Selected entries are queued through the existing reviewed-search download pipeline, preserving managed storage, metadata enrichment, retry behavior, file-integrity safeguards and run locking. Playlist handling is not a separate downloader.
- Report skipped already-present tracks and use the existing potential-match confirmation for non-exact matches. The existing download pipeline currently accepts up to 100 tracks per batch; playlist previews support up to 1000 entries.
- Added playlist URL validation tests and MariaDB-backed exact-duplicate lookup coverage across curated/non-curated tracks, including rejection of missing rows and near-title matches.
- **Still required:** full Go tests, lint, frontend build, Docker build, ZimaOS Compose validation, a published combined test image, and live testing with a real YouTube Music playlist containing existing and new tracks. Verify partial failures and that retries do not redownload successful audio.

**Status:** implementation is in progress. Neither feature is marked runtime-verified or release-ready. Do not merge to the integrated branch or publish the production image until all checks and user acceptance tests pass.

---

## 2026-12-23 — MusicBrainz request pacing and cache reliability

- Consolidated MusicBrainz web-service traffic behind one process-wide serialized request queue with a strict minimum interval of 1.5 seconds between outbound request starts. Artist-credit enumeration no longer adds a second independent pacing lock; artist, recording, and release lookups all share the same limiter.
- Added a bounded 512-entry, 15-minute response cache for successful MusicBrainz WS responses. Identical concurrent lookups are coalesced by the shared queue, and cached byte slices are copied to prevent caller mutation. Successful empty search responses are cached too, preventing repeated no-match searches; errors and 503 responses are never cached.
- Retries for 429/503/502/504 remain serialized through the same queue, respect Retry-After, and log structured warning details. Debug diagnostics record sanitized endpoint, queue wait, request duration, cache hit/miss, and cache size without logging search query text or user metadata.
- Cover Art Archive requests remain outside the MusicBrainz WS limiter/cache and cannot block release/artist verification through this queue.
- Added tests for the 1.5-second interval, cache copy/expiry/bounds, and retained retry/backoff coverage. CI and runtime validation are required before publishing an updated test image. No catalogue reindex, metadata write, verification decision, or deployment is part of this change.

## 2026-12-23 — Release Classification routes by MusicBrainz release type

**Implementation committed on `fix/release-classification-routing`; automated validation and runtime acceptance are pending.**

- Renamed the Album Repair queue from **Single classification** to **Release Classification** and every review action to **Review Release**.
- Review now discovers the actual MusicBrainz release type before choosing the verification scope. A genuine **Single** remains track-scoped; **EPs and Albums** use the same album-scoped workflow and must match the complete local album track set.
- Removed the premature Single-only rejection from track-scoped *lookup* so the UI can inspect the release type first. The backend still enforces that only a MusicBrainz Single can be *confirmed* through the track-scoped verification endpoint.
- Track-scoped review now includes MusicBrainz secondary release types (for example, Album (EP)) so EP classification is visible even though EPs and Albums share the album workflow.
- In the Current album column, verified Singles display `Singles - Primary Artist`; verified EPs and Albums display the saved MusicBrainz release title from the verification evidence (falling back to the catalogue album title only when no saved title exists). The queue also restores the saved release type from durable evidence when the catalogue field is empty, so older verified releases are routed correctly.
- No existing verification decisions, file tags, file paths, or catalogue rows were rewritten by these code changes. No catalogue reindex was run.

**Validation required:** Go tests/lint, frontend checks, Docker build and ZimaOS Compose validation must pass before publishing or installing a test image. Runtime checks must cover one Single, one EP and one Album, including track matching, confirmation, metadata preview, and rollback. Do not reindex the live catalogue as part of this test.

---

## 2026-12-23 — Standalone single release review without catalogue albums

**Implementation committed on PR #53; automated validation and runtime acceptance are pending.** A verified MusicBrainz Single is a track-scoped release identity. An empty `ALBUM` tag and a missing catalogue `album_id` must not disable review or require a synthetic album row.

- Added a track-scoped review builder that loads one indexed track and reviews it against a MusicBrainz release whose primary type is Single.
- Added track-scoped review sessions and durable ledger keys. Album review sessions/records retain their existing album scope; single records use `source_album_id=0` plus `source_track_id`.
- Confirmation still requires a server-issued review token, unique MusicBrainz track match, tenant-contained regular file path, live SHA-256 equality, and an unchanged catalogue path/hash snapshot.
- Metadata imprint snapshot reconciliation now updates the standalone track and its durable ledger evidence without requiring an album verification row.
- Album Repair exposes Review single release for tracks without a catalogue album, displays their track-scoped verified state, and includes them in the Verified Metadata Repair queue.
- Reindex reconciliation now rebinds track-scoped ledger evidence to the current track identity/path without requiring the track to belong to an album. Existing saved file hashes are not silently advanced; changed snapshots remain subject to revalidation.
- Added regression coverage for track-only review identity serialization and evidence-digest stability when catalogue-local track IDs change.

**Safety:** no synthetic album association is created, no audio files are moved or modified by the review action itself, and no catalogue reindex has been run. The new migration only adjusts review-session scope and adds a track identity to the durable ledger.

**Validation status:** pending Go lint/tests, Docker build, ZimaOS Compose validation and the Phase 3 development image workflow. Do not install an image or reindex the live catalogue until all checks pass and the single lifecycle is tested end-to-end.

---

## 2026-12-23 — Verified-release reconciliation fixes and Album Repair Scan implementation

**Code changes committed; automated validation pending on the current head.** The following defects have now been addressed in the PR branch:

- **Wrong-file mapping after Folder Integrity moves/reuses a path:** Verified Metadata Repair now resolves a unique MusicBrainz release-track ID first, then a unique recording ID, and only then considers the saved path. A path fallback is rejected when current embedded identities contradict the saved evidence. Duplicate current-track mappings and duplicate release-track identities remain unresolved.
- **Fresh snapshot validation:** the verified repair queue now calculates SHA-256 from the actual current file bytes for every candidate. It no longer treats a catalogue size/mtime shortcut as proof that the live file is unchanged.
- **Review snapshot indicator:** release review now compares the live file hash with the catalogue hash before counting a snapshot as stable. Missing hashes, stale catalogue hashes, missing files, unsafe paths, non-regular files and hashing failures are surfaced per track. A stale snapshot blocks confirmation before the user reaches the final confirm action.
- **Queue status accuracy:** a changed catalogue track count is now reported as a catalogue grouping/reconciliation issue, not mislabelled as an audio snapshot change. A missing rebuildable verification row is also distinguished from a genuinely changed file. Only a current verified decision with an exact reviewed track set and matching fresh live hashes is shown as verified.
- **Review action accuracy:** a track without a current catalogue album is labelled as needing a catalogue scan, and the inert Review release button is replaced with an explanation. The Verified Metadata Repair queue no longer labels every row “Verified” regardless of its actual state.
- **Artist-credit completeness:** MusicBrainz release review now uses the most specific available artist credit (track-level, then recording-level, then release-level fallback). Previously, when recording-level credit was absent, the review used the release credit only for matching but did not imprint it on the track; this could leave artist IDs and primary artist relationships missing. Explicitly verified release artist IDs are now inherited by track credits only when the ordered artist names match exactly and no conflicting non-empty ID exists.
- **Joined artist roles:** reindex now restores every non-featured artist in an ordinary joined MusicBrainz credit as a primary artist. Only an explicit “feat.” join phrase makes the following artist featured. This preserves both primary artists in credits such as “Aiobahn +81 & DEMONDICE”.

### Album Repair Scan is now implemented

- Added an authenticated, non-destructive **Scan Album Repair** action and backend endpoint.
- It audits both ordinary Album Repair candidates and the durable Verified Metadata Repair queue, reusing their existing safe identity/path/hash resolution rather than implementing a second, divergent matcher.
- The report summarizes verified-and-consistent candidates, changed-file revalidation, catalogue/manual reconciliation, missing primary artists and missing album-artist credits, with track-level explanations.
- The scan does not write tags, move/delete files, alter catalogue rows, change verification decisions, or refresh durable snapshots.

### Regression coverage added

- Reused old path with a different track while the original verified recording exists at a new path; the queue must select the identity-matched moved track and retain verified status only when its fresh SHA-256 matches.
- Live review snapshot checks catch same-size file changes, unsafe traversal paths and missing files.
- Track artist-credit fallback and safe inheritance of verified artist IDs.
- Reindex role assertion for two ordinary joined primary artists.
- Album Repair Scan integration check verifies a healthy moved verified track and confirms the scan leaves audio bytes unchanged.

**Validation status:** Build and Test and Latest Release workflows have been started for the current PR head. Do not treat this implementation as validated or publish/update the ZimaOS test container until those workflows finish successfully. Runtime verification against the actual 9Lana/Caravan Palace library remains required.

**Still open:** verify the named live cases BLUE MOON, BALALAIKA, DYNA MIND, both Let me battle tracks, Lone Digger, and the other historical Singles; use the new scan report to identify any remaining mismatches; then fix any remaining causes without auto-approving changed or ambiguous files.

---

## 2026-12-23 — Album Repair diagnostic scan and verified-release reconciliation (required)

**Add to the same blocking repair effort as the verified-release consistency fixes above.** Album Repair should gain its own explicit, non-destructive **Scan** action, analogous in purpose to Music Management's scan but scoped to Album Repair's verification and repair responsibilities. This is a diagnostic/reconciliation scan, not another general library discovery scan.

### Scan responsibilities

- Refresh and inspect the current catalogue view for relevant tracks: stable track IDs, canonical relative paths, file existence/type, current tags (title, artist, album, album artist), catalogue album assignments, ordered artist-credit relationships, and embedded MusicBrainz release/recording/release-track/artist identities.
- Audit every durable verified-release ledger entry and the current verification rows against the live library and rebuilt catalogue. Include both ordinary Album Repair candidates and the **Verified Metadata Repair** queue, including legacy records that could not be reattached during a scan or reindex.
- Reconcile historical evidence to current files using the established safe identity order: unique release-track ID, then unique recording ID, then exact prior relative path with matching saved SHA-256 snapshot. Require a complete, unique mapping of the entire reviewed local track set to the current files; partial local copies of the MusicBrainz release remain valid, but every locally reviewed track must map safely.
- Compare three distinct sources of truth per track: the durable verification snapshot, the current catalogue snapshot/hash, and a fresh live on-disk SHA-256. Report which values agree or diverge. Distinguish an expected Explo metadata imprint/Keep/Restore transition from a later external file modification, stale catalogue hash, stale queue result, moved/renamed path, or identity/album regrouping.
- Diagnose album/artist relationship drift, including empty `ALBUM` tags for verified Singles, changed catalogue album IDs, unavailable primary artist IDs, unset album-artist tags, missing ordered artist-credit relationships, and files moved by Folder Integrity. Do not infer a relationship from title text alone.
- Refresh the queue/status view after the scan so a completed safe reconciliation is reflected immediately. The scan must report the first failed invariant and an actionable next step for each unresolved item.

### Results and safety contract

Classify results clearly, for example: **Verified and consistent**; **Verified but catalogue reconciliation needed**; **Needs revalidation (live file changed)**; **Moved/renamed but uniquely identifiable**; **Missing file**; **Identity conflict or duplicate**; **Ambiguous mapping**; **Unsafe path or symlink**; and **Incomplete historical evidence / manual review required**.

The scan is diagnostic by default. It must not write tags, move/delete files, invent missing IDs or artist relationships, change a saved verification decision, or silently replace a durable SHA-256 snapshot with the current file hash. A snapshot may be advanced only as part of the existing explicit, confirmed metadata Keep/Restore lifecycle after read-back and audio-integrity checks succeed. A genuinely changed file must remain in **Needs revalidation** until the user completes a fresh live MusicBrainz review and explicit confirmation. Missing, duplicate, conflicting, unsafe, or ambiguous files remain unresolved.

Reuse the existing tenant-scoped scanner, catalogue reader, path-containment resolver, identity matcher, durable ledger and hash-validation infrastructure where appropriate; do not trigger a destructive full catalogue reindex as a side effect. Keep tenant-root containment, symlink rejection, regular-file checks, unique identity mapping, SHA-256 validation, backup/rollback and explicit user confirmation intact.

### Required regression coverage

- Scan a healthy verified album and a verified Single with an intentionally empty `ALBUM` tag; both remain verified and consistent after queue refresh and ordinary scan.
- Scan multiple Singles by the same artist without merging them into one album or losing their individual release/recording/release-track identities.
- Scan the two locally present tracks from the 11-track *Let me battle* release; validate the complete local reviewed set without requiring the other nine MusicBrainz tracks to exist locally.
- Scan freshly verified and Kept `BLUE MOON`, `BALALAIKA`, and `DYNA MIND`; they must not immediately reappear as manual reconciliation cases when their files and evidence are unchanged.
- Scan both *Let me battle* tracks and *Lone Digger*; distinguish a stale catalogue/queue snapshot from a real live-file change.
- Cover unique moved/renamed tracks, missing paths, duplicate identities, conflicting releases, incomplete legacy evidence, artist/album-artist relationship loss, symlink escapes, traversal paths, and changed files. Only uniquely and completely mapped unchanged files may recover a consistent verified state.
- Assert that running Album Repair Scan never mutates audio bytes, tags, paths, folder layout, durable verification decisions, or saved snapshots.

**Priority:** blocking; implement alongside the existing verified-release snapshot, queue-state, partial-release and review-action fixes. The scan is part of the acceptance criteria for resolving the current Album Repair reliability issues, not a cosmetic follow-up.

---

## 2026-12-23 — Critical: verified release review snapshot mismatch for partial local albums

**Observed runtime failure; patch required.** The two locally owned tracks from the MusicBrainz release *Let me battle* by 9Lana both match their release recordings, but confirming the reviewed release fails with repeated diagnostics: `a reviewed audio file changed after review; run a catalogue scan and review the release again`.

### Reproduction evidence

- The local catalogue contains two tracks from the 11-track MusicBrainz release: `Let me battle` (local position 1.1, MusicBrainz 1.1) and `プロポーズ` (local position 1.7, MusicBrainz 1.7).
- Both tracks match by recording ID. The review reports **2/2 local tracks matched** and **2/2 stable file snapshots**. The release's other nine tracks are simply not present locally.
- The user sees the failure repeated against the reviewed audio files when confirming the release. This is a snapshot-validation failure, not evidence that a partial local copy is unsupported or that the two recording matches are wrong.
- The review builder currently derives `FileHash` and the displayed stable-snapshot count from `music_tracks.file_hash`; confirmation independently hashes each file on disk and compares it with the review evidence. Therefore the displayed 2/2 catalogue snapshot count does not, by itself, prove that the review-time hashes match the live files.

### Severity clarification — warnings recur immediately after explicit re-verification

- **Especially serious contradiction:** `BLUE MOON`, `BALALAIKA`, and `DYNA MIND` were just explicitly verified again, yet they still appear in the Verified Metadata Repair queue as **Manual reconciliation required**. This is not merely an old legacy record that has never been repaired; the warning persists despite a fresh verification action.
- The same immediate-recurrence problem affects **both** local tracks in `Let me battle`: `Let me battle` and `プロポーズ - Propose` were just verified/confirmed, metadata was applied and kept, and both retained **Verified release** status, yet the repair queue still reports **Needs revalidation** because snapshots supposedly changed.
- Treat this as a high-severity consistency defect in the verification lifecycle. A successful explicit verification followed by Keep must not leave the same release/tracks simultaneously represented as verified and as requiring manual reconciliation or revalidation unless a subsequent, independently observed file change occurred. Determine whether the queue is stale, the confirmation/Keep snapshot update is incomplete or written to the wrong ledger/catalogue records, or the queue is matching the evidence to the wrong album/tracks.
- Reproduce with fresh timestamps and before/after evidence for these exact releases. Capture the review evidence hashes, live file hashes, catalogue `file_hash` values, track IDs, relative paths, album IDs, durable ledger rows, verification rows, and queue response immediately before verification, after confirmation, after Keep, after queue refresh, and after an ordinary scan. Establish the first transition where the state diverges; do not infer success solely from the UI's Verified label.
- Add a blocking acceptance test: freshly verify and Keep `BLUE MOON`, `BALALAIKA`, and `DYNA MIND`, then refresh Verified Metadata Repair and run a normal scan; all must remain correctly mapped and must not show manual reconciliation if their reviewed files are unchanged. Likewise freshly verify/Keep both `Let me battle` tracks and assert their snapshots and queue status remain valid. A separate deliberate post-verification file modification must still trigger revalidation.
### Additional runtime evidence — Verified Metadata Repair still flags historical verified releases as unresolved or stale

- The Verified Metadata Repair queue continues to show warnings for multiple releases that are already marked **Verified**. The latest report includes:
  - **Manual reconciliation required:** `15` by `tuki.` and the 9Lana singles `Aimai`, `BALALAIKA`, `BLUE MOON`, `DYNA MIND`, `GAME`, `GO ON DOLL`, `チンチロリズム`, and `九尾`. These rows report `Primary: Unavailable`, `Album artist: Not set`, and that one or more previously verified track paths are missing or now belong to different albums. The saved verification is retained, but automatic repair is blocked.
  - **Needs revalidation:** `Let me battle` (both the `Let me battle` and `プロポーズ - Propose` tracks) and `Lone Digger` by Caravan Palace. These rows report that one or more file snapshots changed since verification and require a fresh live release review and confirmation before metadata can be applied.
- Investigate why these warnings persist in Verified Metadata Repair, including whether the rows are genuinely unresolved or whether successful metadata imprint/Keep operations are not being reconciled back into the durable ledger and current catalogue. Do not treat the queue label `Verified` as proof that the current track mapping, artist relationships or file snapshots are healthy.
- For **manual reconciliation required** entries, trace the complete historical evidence-to-current-catalogue mapping: saved relative paths, moved/renamed files, release-track IDs, recording IDs, current album IDs, primary artist IDs, ordered artist-credit relationships, album-artist tags, and durable ledger records. Determine why primary artist is unavailable and album artist is unset despite retained verified decisions. Identify whether the files were moved by Folder Integrity, re-grouped after the intentional empty `ALBUM` tag, split across current albums, or cannot be uniquely matched. Provide a safe, actionable reconciliation path for valid moved files; preserve unresolved status when mapping is missing, conflicting, duplicated or ambiguous.
- For **needs revalidation** entries, compare saved verification snapshots against current on-disk hashes, catalogue hashes and the exact metadata-imprint/Keep/Restore sequence. Determine whether the change is an expected result of Explo's own verified metadata write, a later legitimate file edit/move, a stale snapshot refresh, or an unrelated scanner/reindex mutation. In particular, reconcile the successful `Let me battle` confirmation and Keep behaviour with the queue still reporting changed snapshots for both tracks. Never silently refresh a stale snapshot or auto-approve changed audio.
- Inspect both backend queue construction/status classification and frontend presentation/actions. Ensure that each warning accurately identifies the failed invariant and offers the appropriate next step; a row must not remain indefinitely marked as needing manual reconciliation or revalidation after the exact safe repair has completed. Review action availability must remain consistent with the displayed status.
- Add regression fixtures covering the named examples and categories: multiple verified Singles with empty `ALBUM` tags and artist/album-artist identity; historical verified tracks moved by Folder Integrity; missing or changed paths; successful metadata imprint followed by Keep and queue refresh; ordinary scan and full reindex; and the `Lone Digger` changed-snapshot case. Assert that valid complete mappings recover the verified state and artist relationships, while genuinely unsafe or ambiguous cases remain blocked with precise diagnostics.
- Investigate this alongside the empty-`ALBUM` status issue, partial-release snapshot mismatch, and disabled Review release button. The causes may overlap but must be proven independently. Preserve tenant-root containment, symlink rejection, exact/unique identity mapping, SHA-256 snapshot validation, rollback, and explicit user confirmation.
### New runtime evidence — some tracks in the same release now confirm successfully; investigate the remaining empty-ALBUM cases

- **Updated observation:** the `プロポーズ - Propose` track and the `Let me battle` track in the `Let me battle` album are no longer blocked from confirming the release. When confirmation is allowed, the metadata imprint is applied correctly and both tracks retain their **Verified release** status after the user chooses **Keep**.
- This narrows (but does not prove) the cause of the other tracks appearing as **Needs release review**: their intentionally empty `ALBUM` tag for verified Singles may be involved in catalogue album grouping, verification-row lookup, or durable-ledger reconciliation. Treat this as a leading hypothesis only, not an established root cause.
- Investigate all relevant paths rather than applying a narrow empty-tag workaround: compare the successful `Let me battle` confirmation/Keep/scan lifecycle with affected verified Singles; trace album IDs and track-to-album assignment before and after the `ALBUM` tag is cleared; inspect candidate status calculation, durable-ledger matching, verification-row persistence, queue refresh, normal scan and full reindex reconciliation, and frontend action eligibility.
- Confirm whether a missing/empty `ALBUM` value causes verified single tracks to be split, regrouped, assigned new catalogue album IDs, omitted from a verification lookup, or otherwise detached from their durable verified-release record. Also check alternative causes such as stale hashes/snapshots, incomplete or ambiguous path mapping, stale queue data, and UI disabled-state logic. Compare database records and live file tags for affected and unaffected examples.
- Add regression coverage for: successful multi-track release confirmation and Keep; verified Singles with intentionally empty `ALBUM` remaining verified after Keep, queue refresh, ordinary scan and full reindex; multiple singles by the same artist; and genuinely changed, missing, moved, duplicated or ambiguous files remaining unresolved. Verify that metadata is correctly imprinted and that no synthetic album title is written merely to preserve status.
- Keep the earlier partial-local-release snapshot mismatch and disabled **Review release** action investigations in scope. The fact that these two `Let me battle` tracks now work does not close either issue until the fix is understood and covered by tests. Preserve all path-containment, immutable review evidence, snapshot/hash, unique matching, rollback and explicit-confirmation safeguards.
### Additional blocking UI defect — review action disabled while review is required

- The user also reports that Album Repair rows visibly show **Needs release review**, but the corresponding **Review release** button is greyed out/disabled. As a result, the user cannot open the review flow to resolve the status; this makes the stale-review state a dead end rather than an actionable repair state.
- Trace the frontend state/disabled-condition logic for the Album Repair row and the backend candidate/review-session eligibility checks. Determine why the row's displayed status says review is required while the action is unavailable. Check especially whether a stale or existing verification record, a pending review, loading/error state, missing candidate ID, or a mismatch between row status and action eligibility is incorrectly disabling the button.
- Make the status and action derive from one consistent eligibility result. When a track/release is genuinely eligible for a fresh review, the button must be enabled and open the review flow. If review is blocked for a legitimate safety reason, show a specific reason and the required recovery action instead of presenting “Needs release review” alongside an inert disabled button.
- Add frontend and backend regression coverage for the exact contradiction: a row marked **Needs release review** must expose a usable review action when eligible; legitimate unsafe/missing/ambiguous cases must remain blocked with an explanatory reason. Include coverage for the two-track partial-local-release case and for verified Singles whose ALBUM tag is intentionally empty after Keep.
- Do not resolve this by enabling the button indiscriminately or bypassing backend validation. Preserve all path-containment, immutable review evidence, snapshot/hash, unique matching, and explicit-confirmation safeguards.
### Required patch

- Trace the full file-snapshot lifecycle for both tracks: catalogue scan/hash creation, review-session evidence creation, file hashing at confirmation, metadata proposal preview/apply, Keep/Restore, post-imprint snapshot refresh, and the next ordinary scan/reindex. Identify the exact transition where the stored catalogue hash, review evidence hash, and actual file hash diverge.
- Make the review's **stable file snapshots** indicator truthful: it must reflect a fresh, safe comparison with the actual file snapshots used by confirmation, not merely the presence of non-empty hashes in catalogue rows. Surface a clear per-track stale/missing snapshot diagnostic before the user attempts confirmation.
- Ensure confirmation validates the same immutable review evidence and file identity that the user saw. If any file genuinely changes after review, reject it and require a fresh review; do not silently replace the reviewed hash or refresh it during confirmation.
- Check whether metadata proposal preview or any pre-confirmation action is modifying audio bytes/tags after the review snapshot is taken. If so, sequence the operations correctly or issue a new review snapshot only after an explicitly confirmed metadata operation, while retaining the existing Keep/Restore safeguards.
- Support a partial local copy of a MusicBrainz release: every local track must match uniquely and safely, but the local track count need not equal the full MusicBrainz release track count. Do not require the other nine tracks to be downloaded, and do not weaken unique matching or ambiguity checks.
- Add a focused regression fixture matching this case: an 11-track MusicBrainz release with only local tracks 1.1 and 1.7, each matched by recording ID. Cover successful review and confirmation when live snapshots are unchanged; rejection when either file changes after review; stale catalogue hashes detected before confirmation; and repeated review/confirm cycles.
- Add a separate regression for the already observed Single/Keep workflow: after a user explicitly Keeps verified metadata and the intended `ALBUM` tag is empty, the release must remain marked verified through the post-Keep snapshot refresh and subsequent ordinary catalogue scan. Do not restore a synthetic album name just to preserve verification status. Reconcile durable verification to the current catalogue only when the complete reviewed path set maps uniquely and all saved file snapshots still match; missing, changed, ambiguous, or conflicting tracks must remain unresolved and require review.
- Keep tenant-root containment, symlink rejection, file regularity checks, unique path mapping, SHA-256 checks, and rollback behaviour intact. Never auto-approve a different file or refresh a stale snapshot without an explicit user action.

### Acceptance criteria

- The two-track *Let me battle* subset can be reviewed and verified against the 11-track release when both reviewed files are unchanged.
- The UI's stable-snapshot count agrees with live file validation; stale snapshots are identified per track before confirmation.
- A file changed after review remains blocked with an actionable diagnostic and cannot be silently re-authorized.
- After Keep, an intentionally empty Single `ALBUM` tag remains empty and the durable verified-release status survives an ordinary scan when the exact reviewed files and snapshots still match.
- Changed, missing, moved, duplicated, unsafe, or ambiguously mapped files never inherit verification automatically.
- Automated Go and MariaDB integration tests cover the above cases; CI must pass before publishing or relying on a replacement test image.

**Priority:** blocking for verified-release runtime readiness; address before cosmetic Album Repair work.

---

## 2026-12-23 — Login blocked by pre-session CSRF bootstrap

- Root cause: the frontend's shared `apiFetch` wrapper demanded `/api/ui/csrf` before sending `POST /api/ui/login` (and first-admin bootstrap). In persistent multi-user auth, the CSRF endpoint intentionally returns an empty token when no authenticated session cookie exists, while the backend explicitly exempts these public bootstrap endpoints from CSRF validation.
- This created a deadlock for fresh and expired sessions: the frontend refused to send the login request because no token existed, even though the backend did not require one.
- Fixed by bypassing CSRF acquisition only for the exact login and first-admin bootstrap endpoints. All other mutating requests still require the session-bound token. The cached token is reset after successful login/bootstrap so subsequent mutations fetch the newly issued session token.
- **Security boundary preserved:** no CSRF checks were relaxed for authenticated mutations; login and initial account creation remain the server's explicitly public bootstrap routes.
- **Status:** frontend fix committed; CI and a replacement test image are pending.

---

## 2026-12-22 — Release matching CI assertion corrections

- The latest CI run exposed two stale assertions in `album_release_review_test.go`, not a production compilation or lint failure.
- The unique original-script + romanisation-suffix candidate correctly reports `original-script-title-and-artist`; it no longer claims position was needed to identify the track.
- When multiple same-title/same-artist candidates exist and local position uniquely disambiguates them, the correct evidence is `original-title-artist-and-position`.
- Updated both expectations to match the current matching contract. The production matcher and its ambiguity safeguards were not weakened or changed for this correction.
- The Go test job failed on these assertions; Docker image builds failed downstream because their Dockerfile runs `go test ./...`. The diagnostic-image build and Latest Release image build therefore also stopped before publishing.
- **Status:** assertion fixes committed; rerun CI and image publication before using an updated test image.

---

## 2026-12-22 — Continued track-path rejection investigation

### Additional static findings

- Compared the current feature branch's scanner with the Phase 3 base and the original catalogue-scanner introduction. All versions compute `relative_path` using `filepath.Rel(env.MusicRoot, path)` and store it with `filepath.ToSlash`. The current scanner path format is therefore not a new regression introduced by the verified-release work.
- The release-review builder copies `music_tracks.relative_path` directly into the review evidence. Confirmation passes that exact value to `tenant.ResolveWithinRoot`; it does not join the root twice or otherwise transform the path first.
- The shared resolver implementation itself is unchanged from the Phase 3 base. For a normal existing scanner-produced path under a canonical tenant root, static inspection does not reveal a deterministic reason for it to reject the path.
- This narrows the likely cause to the actual stored catalogue value or live filesystem state, rather than MusicBrainz matching: for example an absolute/legacy stored path, an unexpected traversal component, a symlink/permission problem, or a root/filesystem change between review and confirmation. These remain hypotheses until the new diagnostic category is observed.
- Importantly, the exact message in question is emitted before the confirmation handler's file hash check. A changed audio hash alone cannot explain this particular error; it would produce the separate “audio file changed after review” response.

### Diagnostic hardening added

- Replaced raw resolver-error logging with safe typed categories: `invalid_relative_path`, `path_traversal`, `tenant_root_resolution`, `tenant_path_resolution`, `symlink_escape`, and `missing_tenant_parent`.
- The underlying OS error remains wrapped for internal error inspection, but its path-bearing text is no longer written into the verification diagnostic log or returned by the typed path error's public message.
- Added tests asserting category classification for absolute paths, traversal, symlink escapes, and a missing tenant root, including a check that the public error message does not expose the root path.
- Latest diagnostic commits: `cca2751`, `8cc6441`, `67e6d8f`, `bda673e`. **CI has not yet reported a run for the latest commit**, so this change is not yet validated by the repository's build pipeline.

### Required next evidence

- Run a build containing these diagnostics and inspect the server log for the category emitted when a verification fails. The category will distinguish malformed stored paths, tenant-root resolution, filesystem resolution, and symlink escape without disclosing host paths.
- If the category is `invalid_relative_path`, inspect whether the stored `relative_path` is absolute/empty and trace the catalogue writer that produced it. If it is `tenant_root_resolution`, compare the provisioned tenant root with the mounted container path. If it is `tenant_path_resolution` or `symlink_escape`, inspect the relevant directory components and mount/symlink layout.
- Do not automatically rewrite legacy paths or weaken the resolver. Any migration must first prove a one-to-one mapping from the stored path to a file beneath the tenant's configured music root and verify its file identity/hash.

---

## 2026-12-22 — Path-safety diagnostics added; investigation continues

- Added structured server-side logging at the exact MusicBrainz release-confirmation path-resolution failure. The log records album/track IDs, whether the stored path is empty or absolute, whether the tenant root is absolute, and the resolver's underlying error. Absolute host paths are deliberately not included in the diagnostic log; the user-facing error remains generic.
- Added tenant path resolver tests for a normal scanner-style relative path, absolute/traversal rejection, and symlink-escape rejection.
- This is diagnostic instrumentation and regression coverage, **not yet the underlying runtime fix**. It should reveal whether the affected deployment is passing an absolute/stale path, encountering a root-resolution failure, or hitting a symlink-containment rule. Keep the existing safety checks unchanged until the actual cause is established.
- Commits: diagnostics `2d70e18`; resolver tests `f634d59`. CI status for the latest branch commit has not yet been reported by GitHub Actions; do not treat these changes as validated until the workflow runs and passes.

## 2026-12-22 — Investigation findings: release path rejection, Navidrome Singles grouping and review artwork

### Critical — reviewed-track path rejection: code-level findings, runtime cause still unconfirmed

- The exact confirmation error is emitted when `HandleAlbumReleaseVerification` calls `tenant.ResolveWithinRoot(env.MusicRoot, track.RelativePath)` and the resolver returns an error. The current handler discards the resolver's underlying reason and returns the same generic message for every failure.
- The resolver intentionally rejects absolute paths, empty paths, traversal outside the tenant root, unresolved tenant roots and symlink escapes. These checks are appropriate and must remain.
- The review builder obtains `RelativePath` directly from the tenant catalogue's `music_tracks.relative_path`; the current scanner derives that value with `filepath.Rel(env.MusicRoot, path)` and stores it slash-normalized. The normal new-scan path therefore appears internally consistent in static inspection. No single deterministic path-format defect has yet been proven from repository code alone.
- Because the error is shared across old and newly reviewed tracks, investigate shared runtime inputs first: the actual `env.MusicRoot`, stored `relative_path` values, root canonicalization, and filesystem symlink/mount layout. Do not assume file hashes or MusicBrainz matching are responsible: this specific message is returned before the file hash check.
- **Next diagnostic change:** log a structured, tenant-scoped failure classification at the confirmation boundary (resolver error category, album/track IDs, whether the stored path is absolute, and whether root resolution succeeded). Avoid exposing absolute host paths in user-facing errors. Add handler-level regression tests proving valid scanner-produced relative paths are accepted and absolute/traversal/symlink-escape paths remain rejected. Then reproduce against the user's actual container mount and catalogue data.
- **Status:** exact failing check located; root cause remains unconfirmed. No path-safety checks have been relaxed and no code fix is claimed.

### Navidrome — likely cause identified; safe grouping design still to validate

- Navidrome's documentation confirms that it groups music from tags, not folder names. Its default album persistent ID prioritizes `musicbrainz_albumid`; the documentation for pre-0.65 configurations also includes release date in the fallback identity.
- Explo intentionally imprints the distinct MusicBrainz release ID on each verified Single while setting the common `ALBUM=Single` and primary artist as album artist. Because the MusicBrainz album/release ID takes precedence in Navidrome's default album PID, separate verified releases can remain separate Navidrome albums even when the visible album and album-artist tags match. This is the strongest current explanation for the observed behaviour; the user's actual Navidrome PID override has not yet been inspected.
- Navidrome supports custom imported tags and allows a custom tag to participate in album PID generation, but custom tag definitions and PID changes require a Navidrome configuration file and a full library scan. A possible design is a dedicated Explo album-grouping tag with a stable artist-level Singles group key, while retaining each real MusicBrainz release ID in its standard field. The PID scheme must also preserve distinct ordinary album releases; do not adopt a global fallback that silently merges same-title albums.
- Navidrome's current documentation does not describe a native artist-page Singles category driven by MusicBrainz release type. Distinguish the desired outcome (one artist-level Singles collection versus a separate Singles section) before choosing the final integration. A folder-only change cannot solve either presentation issue.
- **Next validation:** inspect the running Navidrome version and effective `PID.Album` setting; test a small fixture containing two distinct verified singles by one artist, a second artist's single, and ordinary same-title/different-release albums. Verify grouping after a full Navidrome scan and confirm Explo still reads and preserves the original MusicBrainz release IDs.
- **Status:** likely cause identified from Navidrome's documented PID precedence; no tag or Navidrome configuration change implemented yet.

### Low priority — missing embedded cover in MusicBrainz release review

- The release-review UI's small cover preview is the local track-artwork component. It requests `/api/ui/metadata/repair/artwork?path=...`; it is not currently a Cover Art Archive image supplied by the MusicBrainz release-review response.
- The backend resolves the tenant-relative path, asks FFmpeg to extract the first video stream as JPEG, then falls back to known sidecar filenames. If both paths fail, it returns 404 and the frontend silently renders “No cover”; the FFmpeg diagnostic is currently discarded.
- **Next diagnostic step:** distinguish missing embedded art, FFmpeg extraction failure/timeout, invalid image output, path-resolution failure and absent sidecar. Test representative MP3/FLAC/Ogg/Opus files with attached-picture streams and sidecar covers. Keep this low priority until the reviewed-track path defect is resolved.
- **Status:** preview data flow located; precise failure cause still unknown.

---

## 2026-12-22 — Navidrome Singles grouping discrepancy

### Follow-up required — Navidrome still presents verified singles as separate albums

**Observed runtime behaviour; investigation required before changing metadata or folder conventions.**

- Although Folder Structure Check / Folder Integrity now correctly moves verified singles into the artist-level `Singles` folder, Navidrome still displays the songs as individual albums instead of grouping them as singles under the artist.
- Investigate how Navidrome's scanner and Subsonic API derive album identity and grouping, including whether the current embedded `ALBUM=Single` convention, album-artist tags/IDs, release identifiers, directory layout, or Navidrome's own album-grouping behaviour are responsible.
- Establish whether Navidrome supports a safe and consistent way to present these tracks as one artist-level Singles collection without collapsing genuinely distinct releases or corrupting Explo's catalogue identity.
- Reproduce with a small controlled set containing multiple verified singles by one artist, singles by multiple artists, and at least one ordinary album. Compare embedded tags, Explo catalogue records, filesystem paths, and Navidrome's indexed album/artist results before and after a Navidrome rescan.
- Evaluate any proposed change against Navidrome's supported metadata/Subsonic behaviour. Do not assume that folder placement alone controls album grouping, and do not rewrite release IDs or album metadata merely to force a visual grouping.
- Any eventual fix must preserve each track's verified MusicBrainz release evidence in Explo, keep distinct single releases distinguishable where required, avoid merging unrelated albums, and remain stable across Explo scans/reindexing and Navidrome rescans.
- **Status:** Folder Integrity's physical routing into the artist-level `Singles` folder is confirmed working; Navidrome presentation/grouping is a separate unresolved integration issue. No fix is implemented or validated yet.

---

## 2026-12-22 — Verified-release reviewed-track path safety regression and review artwork

### High priority — reviewed track paths are repeatedly rejected as unsafe

**Observed runtime regression; root cause not yet identified; investigation and fix required.**

- The application reports: `a reviewed track path is no longer safe; scan and review the album again`.
- This is not an isolated legacy-data case: it has been observed with every preverified track and with every track the user attempts to verify in the current workflow.
- Treat this as a blocking defect in the verified-release review / confirmation path-safety checks. Do not dismiss it as expected stale-path protection or ask the user to repeatedly rescan and review without first identifying why valid reviewed paths are being rejected.
- Trace the complete path lifecycle from candidate enumeration and release review through confirmation, metadata preview/imprint, Keep/Restore snapshot refresh, ordinary catalogue scans, and Folder Integrity moves. Compare the reviewed path, tenant music root, normalized/resolved path, symlink/containment checks, current catalogue path, and the stored evidence path at each boundary.
- Determine whether the common failure is caused by path normalization or case handling, root-relative versus absolute path confusion, stale catalogue/evidence paths, a scan/move race, symlink resolution, or a mismatch introduced when metadata imprinting refreshes evidence. These are investigation hypotheses, not established causes.
- Add regression tests covering both historical preverified tracks and newly reviewed tracks, including repeated scan/review cycles and paths under the actual tenant music root. Tests must prove valid unchanged paths are accepted, while traversal, symlink escape, wrong-tenant paths, missing files, and genuinely changed/moved files remain safely rejected or routed to revalidation.
- Fix the underlying cause without weakening tenant-root containment, symlink protections, file identity/hash checks, or stale-file safeguards. A valid reviewed path must remain usable through the intended workflow; genuinely changed or unsafe paths must still require revalidation.
- **Acceptance criteria:** a previously verified track and a newly reviewed track can both complete release confirmation and metadata imprint without the unsafe-path error; the result survives Keep/Restore and a subsequent catalogue scan/reindex; unsafe and changed paths remain blocked with an actionable diagnostic.
- This issue takes priority over all cosmetic Album Repair work and must be resolved before treating verified-release workflows as runtime-ready.

### Low priority — missing embedded cover in MusicBrainz release review

- After a release has been found, the embedded-cover preview inside **MusicBrainz release review** displays “No cover”.
- Investigate why the local embedded artwork lookup/preview is not resolving for the reviewed release and correct the preview when practical.
- This is a low-priority presentation issue. It must not delay investigation or resolution of the reviewed-track path safety regression.

### Runtime confirmation — Folder Integrity Singles routing

- User has confirmed that **Folder Structure Check / Folder Integrity correctly moves verified singles into the artist-level `Singles` folder**.
- Record this as a successful runtime observation for verified-Single routing. Do not continue listing the basic verified-Single move into `Singles` as unverified.
- Continue to retain regression coverage for collision handling, idempotency, curated/non-curated partition preservation, embedded metadata integrity, and catalogue identity after a subsequent scan.

---

## 2026-12-21 — Album Repair original-script matching with romanised suffixes

- The release-track matcher now retains the complete local title as its first candidate and may additionally compare the original-script prefix of a narrowly defined title form such as `九尾 - KYUBI`.
- The additional candidate is only generated when the prefix contains non-Latin letters and the suffix is Latin-script; Latin-only hyphenated titles and non-Latin suffixes remain intact.
- This is matching-only logic. It does not rewrite tags, title fields, album names, filenames, or folder paths.
- The existing ordered artist-credit compatibility, unique release-track assignment, known disc/track-position corroboration, and stable SHA-256 requirements still apply. Ambiguous or conflicting matches remain unresolved.
- Added tests for the KYUBI-style original-script/romanisation form and negative cases. CI validation pending.

# Explo Development Roadmap

> **Last reviewed:** 2026-12-21
> **Repository:** t9511891-star/Explo  
> **Current integrated branch:** `release/integrated-phase3-music-management`  
> **Integrated commit:** `6a7ae867f8c67c4b723cc6cc24603ebad668d370`  
> **Source branch:** `release/integrated-phase3-music-management`  
> **Previous integrated baseline:** `0f67dab67a72fcd5aa642f079247835088e7950c`

This is the authoritative development and testing roadmap for this Explo fork. It records what is present in the repository, what has automated test coverage, what still needs real-world verification, and what remains planned or deliberately deferred.

## Status definitions

- **Implemented** — implementation exists in the repository. This does not imply complete end-to-end verification.
- **Automated checks present** — tests or CI exercise at least part of the feature.
- **Runtime testing required** — the feature still needs to be exercised in a real deployment or against representative user data.
- **Partial / planned** — only part of the intended capability exists, or further implementation is required.
- **Deferred / excluded** — intentionally not part of the current implementation priority.

A successful CI run verifies only the jobs that actually ran. It does not prove that every user journey, provider integration, media format, deployment environment, or recovery scenario works.

## Roadmap maintenance rules

This file must be updated whenever development changes the project's scope or status. This is a required part of implementation work, not optional documentation cleanup.

1. When a feature is added, record it under the correct phase and identify whether it is implemented, automatically tested, and/or awaiting runtime testing.
2. When a feature is changed, update its description, dependencies, test requirements, and status where relevant.
3. When a feature is removed, remove it from active work and record the removal or rationale in the change log. Do not silently leave obsolete requirements marked as active.
4. When a feature is deferred, explicitly mark it deferred and preserve the reason if known.
5. When tests are added, pass, fail, or are completed manually, update the testing checklist and status. Never mark runtime testing complete solely because unit tests or CI passed.
6. When a phase's scope changes, update both its phase section and the consolidated status table.
7. Update the reviewed date and add a concise entry to the change log.
8. New development branches must be based on the complete previous integrated branch, preserving all previously implemented features. The roadmap must travel with that integrated history.
9. Before starting a new feature, review this roadmap against the current repository so existing functionality is not reimplemented and outstanding work is not lost.

The person implementing a change is responsible for updating this document in the same change/PR/commit whenever practical. If implementation is performed in multiple steps, update the roadmap as soon as the feature's status or scope changes materially.

---

## 2026-12-20 — Prevent duplicate artist identities during catalogue scans (in progress)

The catalogue scanner previously used MusicBrainz ID lookup exclusively when an ID was present, but normalized-name lookup when it was absent. This allowed the same artist to be inserted twice when one file was indexed without an MBID and another file supplied one. Name-only lookup could also attach a track to an artist record that already carried a different MBID.

The scanner now:
- Resolves an existing MusicBrainz ID first.
- Claims a legacy name-only artist row only when exactly one such row exists for the normalized name.
- Reuses an existing MBID-backed row for name-only metadata only when it is the sole catalogue identity with that name; rejects ambiguous name-only matches rather than guessing.
- Leaves ambiguous legacy name-only duplicates untouched rather than merging identities without evidence.
- Rechecks the canonical MBID after concurrent insert/update conflicts to avoid duplicate rows during overlapping scans.

Added MariaDB integration coverage for both indexing orders (name-only first, then MBID; and MBID first, then name-only), asserting one artist identity and consistent track relationships for each artist. Automated CI and the integration test still need to run.

**Existing catalogue cleanup remains separate:** this prevents new duplicates but does not automatically merge existing duplicate artist records. Existing records and their track/album relationships require a reviewed reconciliation, especially where conflicting MusicBrainz IDs exist.

### Artist identity reconciliation implementation status (2026-12-20)

- Added tenant-scoped duplicate identity listing for Find Tracks → Metadata Repair, returning each same-normalized-name artist's catalogue ID, display/sort names, MusicBrainz ID and related track/album counts.
- Added an explicitly confirmed transactional reconciliation endpoint. It transfers direct track/album artist references and ordered track/album artist-credit relationships, transfers an MBID only when the canonical record has none, and deletes the source identity only after all reference updates succeed.
- Reconciliation rejects different normalized names, conflicting non-empty MBIDs, and collisions where source and canonical identities occupy different positions in the same track or album credit. These cases are left unchanged.
- Added a Metadata Repair review-and-confirm panel for selecting a canonical identity and merging one source identity at a time.
- Added MariaDB integration tests for successful reference transfer/MBID carry-over, conflicting MBIDs and ordered-credit collisions. They require CI's TEST_MARIADB_DSN; no successful run is recorded yet.
- **Still required:** run Go/frontend/lint/Docker CI; expand preview to show affected track and album records (not only counts); exercise the workflow against existing duplicate catalogue data; verify the subsequent scan retries failed files such as BALALAIKA. The implementation is not yet release-ready.

## 2026-12-21 — Dedicated Album Repair workflow (implementation in progress)

- Added a tenant-scoped, read-only candidate inventory endpoint and frontend API client. It returns track/catalogue IDs, title, primary artist and full artist credit, current album and album-artist credit, path, curation partition, and any MusicBrainz release IDs already present in tags/catalogue.
- Added a dedicated Album Repair screen with independent per-track selection, pagination/filtering, per-track metadata previews, and a batch apply path that reuses the tenant-locked, backup-backed metadata repair batch service. It writes canonical `ALBUM=Single`, aligns album artist and album-artist credit to the primary track artist, clears the album/release identity tags, and preserves track artist credits. The screen offers explicit keep/restore after application. No physical file or folder moves are performed here.
- **Important:** a MusicBrainz ID read from a file tag is not treated as verified. Until live MusicBrainz release validation and persistent verification state are implemented, all non-Single catalogue tracks are shown; tracks carrying a release ID are held back from single conversion, while tracks without one remain manual-review candidates. The queue must not be treated as a final single-vs-album classifier. Album-group verification, release lookup/manual ID validation, and automated coverage of the new endpoint/UI/apply flow remain outstanding.

## 2026-12-21 — Dedicated Album Repair workflow (scope agreed; implementation pending)

Album Repair is a distinct workflow within Music Management → Metadata Repair. It must not be hidden among per-track metadata repair proposals or run automatically during scans.

The workflow has two independent review areas:

1. **Single classification queue**
   - List tracks that are not already explicitly marked with canonical embedded `ALBUM=Single` and are not associated with a verified MusicBrainz album release.
   - Show each track separately with title, artist/artist credits, current album tag, path and relevant identifiers.
   - Each row has an independent selection control. Bulk apply changes only the exact selected track IDs; unchecked rows are ignored, including tags, album identity, album-artist credits, paths and catalogue relationships.
   - Applying single classification writes `ALBUM=Single`, sets album artist and album-artist credit to the track's primary artist, clears incompatible album/release identity fields where safe, and targets `Singles` directly beneath that primary artist in the existing curated/non-curated partition.
   - Multi-artist track credits remain intact; album artist remains the primary track artist. Selection/application must be tenant-scoped, stale-state checked, collision-safe and recoverable.

2. **Album verification and metadata consistency queue**
   - Group tracks by apparent album identity, including normalized album title and relevant artist/credit context, and identify groups whose album metadata is not verified.
   - Offer MusicBrainz release lookup and manual MusicBrainz Release ID entry. Validate the ID against MusicBrainz and check plausible title, artist-credit and track-list compatibility; a syntactically valid UUID alone is not verification.
   - Verification applies the chosen release identity and album-level metadata consistently to every track in the reviewed album group, not just the initiating track. Preserve track-specific metadata and unrelated artist credits.
   - Flag tracks sharing the apparent album/group but with missing, inconsistent or incomplete album metadata, including missing/mismatched release IDs and album-artist credits. Show discrepancies before group-wide corrections.
   - Preview and apply album-level changes transactionally/recoverably across embedded tags, catalogue identity/relationships and folder paths. Ambiguous artist-credit mappings remain flagged rather than guessed.

The queues are mutually exclusive in intent: single classification must not verify or attach a track to an ordinary album; album verification must not mark tracks as singles. Existing verified albums should not appear in the unverified single-candidate queue solely because an individual track lacks a tag. Existing `ALBUM=Single` tracks are excluded from ordinary album verification unless the user explicitly chooses a separate correction action.

The earlier inferred “album tag matches track title” checkbox is superseded and must be removed. Real-album romanisation remains a separate reviewed album-level operation that preserves the source-script title in a dedicated original-title field and applies the chosen display/folder title consistently to the whole verified album.

Required automated coverage: exact selected-ID application (unchecked rows unchanged); single and multi-primary/credited artist cases; curated/non-curated paths; existing Singles directory reuse; path collisions and rollback; verified release ID validation; group membership and incomplete-metadata detection; group-wide tag/catalogue/path consistency; conflicting MusicBrainz credits; stale review rejection; tenant isolation; Folder Repair idempotence; and regression coverage proving ordinary album romanisation is unaffected. Runtime verification against the user's ZimaOS/Navidrome library remains required.

## 2026-12-21 — Explicit single album identity and artist-level Singles folders (implementation planned)

Replace album-name/fallback inference with an explicit embedded album tag convention for singles:

- A track classified as a single has embedded `ALBUM=Single` (exact canonical value).
- Its folder is `Singles` directly under its own primary track artist, inside the existing `curated` or `non-curated` partition. Never inherit another album's album artist or release identity.
- For a single, set the album artist/album-artist credit to the same primary artist as the track artist. Multi-artist track credits remain track credits; the single's album artist is still the primary artist.
- Folder Repair must recognize this special album identity and keep singles under the correct artist's `Singles` directory. It must not move them into a conventional album folder based on stale or mismatched catalogue album metadata.
- Replace the previous optional “album tag matches track title” fallback checkbox with an explicit, reviewed single-conversion action that writes the canonical album tag and album-artist metadata together, previews the target folder, and applies the metadata/path/catalogue changes as one recoverable operation.
- Keep album-title romanisation as a separate feature for genuine albums in non-Latin scripts. Preserve the original album title in its dedicated metadata field and store the romanised album title as the display/folder title only through the reviewed album-level workflow. Album romanisation must not determine single status.

Required coverage: single conversion with one and multiple primary/credited artists; curated and non-curated paths; existing `Singles` directory reuse; collision and rollback handling; Folder Repair stability; Navidrome scan/grouping; ordinary album romanisation unaffected. Runtime verification against the user's ZimaOS/Navidrome library remains required.

## 2026-12-21 — Album Repair empty CSRF response handling (implementation committed; CI pending)

The Album Repair release lookup was returning a valid per-track match, but subsequent metadata-preview requests could surface a raw browser JSON parse error when the CSRF bootstrap response body was empty or malformed. The frontend previously called `res.json()` unconditionally for `/api/ui/csrf`, so the preview request was never sent and no metadata proposal was created.

- Updated the CSRF bootstrap to read the response body safely and use the existing session-bound `explo_csrf` cookie as a fallback when the JSON body is unavailable. The server still validates the token; this does not bypass CSRF protection.
- If neither response nor cookie provides a token, the UI now reports a clear authentication/bootstrap error and explicitly states that no metadata request was sent.
- This change does not alter matching logic, audio tags, catalogue metadata, or files.
- **Still required:** frontend build and CI; verify in the affected deployment that Album Repair can create metadata previews and that no raw JSON parse errors remain. If the cookie fallback is unavailable, inspect the actual `/api/ui/csrf` network response and deployment authentication mode before further changes.

## 2026-12-21 — Clear accumulated Album Repair track diagnostics (implementation committed; CI pending)

Album Repair now has both:
- **Clear this track** inside each expanded track-diagnostics section.
- **Clear all diagnostics** beside the candidate search/refresh controls, with the current total shown when nonzero.

These controls clear only the visible in-memory diagnostic messages. They do not modify audio files, tags, catalogue records, metadata proposals, rollback backups, or Keep/Restore state. Diagnostics can be regenerated by repeating the corresponding review/preview operation. This is a presentation cleanup only.

## 2026-12-21 — Reuse server-validated MusicBrainz review evidence on confirmation

- Release review now stores the exact MusicBrainz response-derived match evidence in a tenant-local, short-lived review-session table and returns a cryptographically random, 20-minute review token.
- Confirming a release consumes that server-issued token and stored evidence; it no longer makes a second MusicBrainz API request. This removes the redundant upstream dependency that caused users to repeat confirmation during HTTP 503 outages.
- The backend rechecks the current tenant catalogue track set and every indexed SHA-256 file snapshot against the reviewed evidence before accepting verification. Expired, missing, mismatched, or already-consumed review sessions are rejected and require a fresh review.
- Review sessions are tenant-scoped, expire after 20 minutes, are cleaned up opportunistically, and are deleted in the same transaction that records successful verification. The browser cannot supply or alter the authoritative MusicBrainz evidence.
- Rejection remains an explicit user decision and does not require a successful MusicBrainz lookup.
- This changes only verification evidence handling and the tenant catalogue schema; it does not write audio tags, move files, or change folder paths.
- **Validation pending:** migration tests, Go tests/lint, frontend build, Docker build and full GitHub Actions must pass. Runtime test must verify one review + one confirmation succeeds during a MusicBrainz outage after the review has loaded, while stale hashes, expired tokens and cross-tenant tokens are rejected.

## 2026-12-21 — Album Repair release confirmation empty-response handling (fix committed; CI pending)

The release verification POST handler commits the tenant-scoped verification transaction and returns HTTP 200 without a response body. The frontend previously called `res.json()` unconditionally after every successful response. As a result, a successful database commit was reported in the UI as `JSON.parse: unexpected end of data`, making the user believe confirmation had failed and encouraging repeated clicks.

- Updated the frontend API client to accept the endpoint's empty HTTP 200 success response while still parsing a non-empty JSON response if the server provides one.
- A MusicBrainz HTTP 503 remains a genuine upstream failure: the verification handler independently re-fetches the release before committing, and its request layer retries transient failures. Repeating confirmation after a 503 can therefore issue another upstream lookup; this must be improved separately so a transient provider outage does not make the user repeat the whole confirmation workflow.
- This is a response-handling correction only. It does not change release matching, verification criteria, metadata tags, audio files, or folder paths.
- **Still required:** run frontend build and CI; verify that a successful confirmation updates the UI without a JSON parse error and that a transient 503 leaves the release pending rather than falsely reporting success.

## Current repository and release baseline

- **2026-12-18 — Music Management purge control layout correction (in progress).** The non-curated purge action must not become a third flex-column item between the Tracks/Albums/Artists selector and the scope/search controls. Keep the existing flat, single-row toolbar arrangement; place the text-style purge action alongside the scope controls only while Tracks + Non-curated is selected. At desktop widths the view selector, scope controls, purge action and filter should remain aligned without forcing either segmented selector into an unintended second row. Preserve the existing review-first purge flow and its visibility conditions. Add responsive/layout regression coverage where the frontend test setup permits; verify the toolbar at desktop and narrow viewport widths.

- **2026-12-18 — Safe default romanisation for manual track downloads (in progress).** YouTube Music search results with a provider-verified romanised title now default to the romanised suffix during download; users can explicitly choose “Keep original only” or another alternative. The source-script title remains separately retained. Provider suffix cleanup now compares canonical alphanumeric forms and removes repeated variants such as spacing-only spellings of the same romanisation, while preserving unrelated translations/qualifiers. Han-only CJK titles are no longer guessed as Japanese when language detection is uncertain; unsupported/ambiguous readings remain untouched. Added regression tests for repeated suffix variants and translation preservation. CI/runtime verification is pending. Album title rewriting is deliberately excluded: it must be handled as one album-level operation across every track and validated against filesystem and Navidrome grouping before it can be enabled. Existing-library scans now flag non-Latin titles that lack a romanisation tag, without generating or applying a guessed reading. Language-aware suggestions and the review/apply/restore workflow remain planned follow-up work.


- **2026-12-18 — Merge Music curation and non-curated bulk purge (PR #20).** Merged at `e7e7ab5dbb6fc382709e4aaf782a0d4ad96b4b38`. Music Management exposes the greyed text-style purge entry only for Tracks + Non-curated. The review modal enumerates the complete active non-curated track set and submits the exact reviewed ID set; if the catalogue changes after review, the server rejects the stale confirmation. The final purge removes tenant-owned audio files, playlist memberships, track rows, orphaned album/artist records and empty non-curated album folders. Audio files are staged within the same filesystem and restored if the database transaction fails. Deleted-track history stores title and artist with a 30-day expiry. Per-track curation copies the audio file plus artist/album image sidecars into the curated folder hierarchy, reuses existing destination folders, refuses audio-file overwrites, and splits album catalogue entries when an album is only partially curated or reuses an existing curated album record. Added MariaDB-backed integration coverage for the full purge/history flow and partial-album curation, plus file-copy tests. PR #20 CI run `50367283489` passed Go tests, Docker build, Go lint and ZimaOS Compose/MariaDB bootstrap. Runtime acceptance against the user's live ZimaOS/Navidrome library remains outstanding; the release image build is tracked separately.


- **2026-12-18 — Merge Music Management activity output and Navidrome matching fallback (PR #19).** Merged at `d15b2e3a402aa3903bf2bedbfce2884771912ef1`; CI run `50359267575` passed Go tests, Docker build, Go lint and ZimaOS Compose/MariaDB bootstrap. The collapsible, timestamped Music Management output panel logs catalogue navigation/filtering, scans, identifier repair and deletion actions. The Subsonic client now retries MusicBrainz track-ID matching whenever title search returns no acceptable tenant-eligible match, with per-track candidate diagnostics and run-wide matched/unmatched totals. Runtime verification of the panel and Navidrome playlist synchronization remains outstanding. The 25-track log supplied for investigation did not include per-track search diagnostics, so it did not establish the original warning's sole cause.

- **2026-12-18 — Merge safe track deletion.** PR #18 was squash-merged into `release/integrated-phase3-music-management` at `f189e7fc14ee32532f89b56a983d55fe267fb5cd`. The merged deletion feature passed the Go tests, frontend build, Docker build, ZimaOS Compose/MariaDB bootstrap and lint workflow. The separate runtime acceptance test in the user's ZimaOS/Navidrome environment remains outstanding.

- **2026-12-17 — Add two-step tenant-scoped track deletion.** Music Management track metadata popups now expose a red Delete song action that opens a separate confirmation dialog, preventing the initial click (including a double-click) from immediately deleting anything. The confirmation shows the selected track and includes an unchecked-by-default option to purge its catalogue record and playlist memberships, clean up album/artist records that become unused, or otherwise retain the catalogue row as missing. Both modes remove only the selected regular audio file after validating that its path remains within the authenticated tenant's music root; symlink, traversal and non-file targets are rejected. Added path-safety unit tests and MariaDB-backed integration coverage for normal deletion and full catalogue purge. PR #18 was merged on 2026-12-18 after CI run 50036684505 passed Go tests, frontend build, Docker build, ZimaOS Compose/MariaDB bootstrap and Go lint; runtime acceptance remains pending. The database option purges Explo's tenant catalogue data, not external service records, backups or unrelated system logs.

- **2026-12-16 — Artist artwork management and Music Management artwork presentation.** Added a third Artist mode to the existing repair-folder picker, allowing users to select an artist directory (including nested album folders), upload artist artwork, preview the proposal, and apply/accept/restore it with a verified backup. Artist images are stored as `artist.jpg` (or replace an existing `artist.*` file) at the selected artist-folder root, separate from album `cover.jpg` and embedded track artwork. Added tenant-scoped Music Management artwork delivery for embedded track art, album sidecars, and artist sidecars, and displayed thumbnails in track/album/artist lists and detail popups. Navidrome artist art uses `ArtistArtPriority` and recognizes `artist.*` in artist folders and album folders; automated remote artist-image lookup is not implemented because MusicBrainz/Cover Art Archive provides release artwork rather than artist photos. Runtime UI and Navidrome refresh behavior still require acceptance testing.


- **2026-12-16 — Isolate ReplayGain completion status from Find Tracks.** ReplayGain previously reused Find Tracks' generic `message` and `error` state, so its successful completion notice could remain visible after switching back to Find Tracks. ReplayGain now has dedicated message/error state for start, completion, stream-end and stream-error outcomes; only the Metadata Repair page renders those notices. Download/search status continues to use its own state. Frontend build and browser regression verification are required before release.


The current integrated baseline is branch `release/integrated-phase3-music-management` at merge commit `e7e7ab5dbb6fc382709e4aaf782a0d4ad96b4b38`.

The integrated CI workflow checks frontend build, Go tests, Docker build, Compose/database bootstrap and tenant provisioning validation, plus integrated image publishing. The current integrated build and image-publish run is [GitHub Actions run 49764894412](https://github.com/t9511891-star/Explo/actions/runs/49764894412); all jobs completed successfully.

The CI result does not replace the real ZimaOS first-install, multi-user, music-library, provider, or backup-restore test plans below.

The integrated image tag is:

    ghcr.io/t9511891-star/explo:integrated-phase3-music-management

**Current integration (2026-12-16):** album-aware metadata repair and the tenant-safe private folder browser were merged into this release branch by PR #8, merge commit `635d1568482e02e8d3aac04fc2f4eee7c7c909d1`. The integrated branch includes all previous features. On this commit, Go tests, frontend build, Docker build, ZimaOS Compose/MariaDB bootstrap and tenant privilege checks passed. The integrated image was published as `ghcr.io/t9511891-star/explo:integrated-phase3-music-management`. Runtime browser and ZimaOS acceptance testing remains outstanding.

**Deployment template:** `docker-compose.multi-user.yaml` uses the published integrated image and pins MariaDB to `11.4.14`. It requests the Compose project name `explo-test`, explicit container names (`explo-test`, `explo-test-db`, `explo-test-init`) and the ZimaOS display title `Explo-Test` (leaving the existing CasaOS application ID unchanged). All persistent application data now uses the fixed, application-named host directory `/DATA/AppData/explo-test/{secrets,bootstrap,mariadb,config,data}` rather than ZimaOS's generated `$AppID`; the music library remains separately mounted at `/media/Internal HDD-Storage/Navidrome/explo-test`. This deliberately decouples storage naming from ZimaOS's internal AppID. ZimaOS may still override Compose/container naming; verify those separately after import.

**Documentation follow-up:** docs/MULTI_USER_RUNTIME_TEST.md needs review against the current automatic music-directory creation and current image/tag setup. Do not use its older manual music-root instructions as the authoritative current setup flow.

- **2026-12-15 — Add manual MusicBrainz track and artist identifier repair.** Track details now expose editable MusicBrainz track/recording and artist MBID fields using the existing review-first metadata repair flow. Values are UUID-validated, previewed, applied with the existing audio-file backup, then explicitly accepted or restored. Accepted values are synchronized to the tenant catalogue; scanner extraction also treats the standard MUSICBRAINZ_TRACKID tag as the recording MBID used for scrobbling. Added unit coverage for UUID validation, MP3/FLAC/Ogg tag mapping and catalogue extraction; only fields explicitly edited by the user are included in a proposal, preventing an unedited identifier from being accidentally cleared. Execution of tests and live audio/scrobbling verification remain pending.


**Duplicate-detection isolation hardening (2026-12-15):** tenant-mode media-server searches now fail closed when the tenant music root is absent, rather than accepting unfiltered server-wide search results. The local MPD lookup also validates that its search directory resolves inside the tenant's allocated music root. Regression tests cover missing-root fail-closed behaviour, cross-tenant copies remaining downloadable, and MPD rejection of another tenant's directory. Automated execution/CI result is recorded after the corresponding checks complete; live media-server verification remains required.

## Phase 3 / Music Management — recommended implementation order

The following order is intentional: stabilize file discovery and catalogue correctness before adding operations that modify files or build further workflows on catalogue identity.

1. [x] **Library scanner reliability:** verify the configured root, supported formats, directory exclusions, symlinks and traversal errors; make scan results auditable. Automated tests pass; actual library comparison remains a user acceptance check.
2. [x] **Safe catalogue reconciliation:** only mark tracks/albums missing after a complete, error-free scan; expose partial/failed scans clearly. Failed and partial scans are surfaced with path diagnostics and never mark older tracks/albums missing.
3. [x] **Music Management live filtering:** implement view-specific, debounced filtering with correct empty states and stale-response protection. Tracks/Albums/Artists and the independent all/curated/non-curated scope are applied separately.
4. [x] **Safe track deletion and optional catalogue purge:** delete the selected tenant-owned audio file through a two-step confirmation; optionally purge the track row, playlist associations and newly orphaned album/artist records. Path-safety unit tests and MariaDB integration coverage are present; CI and runtime acceptance remain pending.
5. **Library Integrity filepath ↔ metadata conflict detection and correction (high priority):** compare each audio file's actual artist/album/track folder path with its embedded and catalogue metadata; flag mismatches and offer a reviewable move proposal. Allow either accepting the suggested folder correction or manually editing the relevant metadata first, then move the file to the canonical artist/album/disc hierarchy, creating missing destination folders safely. Preserve curation partition, filename/extension and disc structure unless explicitly changed; prevent collisions and traversal, keep tags/catalogue/path synchronized, and provide rollback/recovery. Add tests for detection, manual edits, folder creation, existing destinations, collisions, multi-artist credits, curated/non-curated paths and tenant isolation.
6. **Safe filename editing:** implement tenant-root-confined renames and consistent catalogue/path updates.
6. **File-browser clear/reset:** distinguish clearing a selection from resetting the browser to its initial root.
7. **Incremental Metadata Repair updates:** update only findings affected by a repair.
7. **Metadata Repair — duplicate artist identity reconciliation (new, high priority):** keep this workflow inside Find Tracks → Metadata Repair, not as a separate Music Management feature. Detect artist records sharing a normalized name and present their MusicBrainz IDs, track/album relationships, and relevant artist-credit context. Let the user select a canonical artist identity, preview all affected relationships, and explicitly confirm reassignment. Never auto-merge records with conflicting MusicBrainz IDs; require explicit user resolution. Preserve artist-credit ordering and multi-artist relationships, prevent duplicate join rows, and delete a redundant artist row only after all dependent relationships have been safely transferred. After reconciliation, allow affected failed catalogue indexing to be retried so files such as BALALAIKA can be indexed. Include dry-run/preview, transactional rollback on failure, tenant isolation, and MariaDB integration tests. This is a Metadata Repair capability and must be presented alongside the existing integrity findings and artist-credit repair tools.
8. **Library Integrity romanisation workflow (partial):** the scanner now detects non-Latin titles without a romanisation tag and exposes those candidates in the integrity report without changing metadata. Still required: language-aware suggestions, verification of existing romanisation, review/apply/restore through the metadata-repair pipeline, and the requested finding order.
9. **Artwork improvements:** add safe URL-based artwork input and complete artist-artwork lookup/repair.
10. **Navidrome playlist reliability:** reproduce and fix current track matching and playlist publishing before adding management UI.
11. **Playlist Management:** add tenant-scoped CRUD, track ordering and non-destructive two-way Navidrome synchronization.
12. **Curated/non-curated entity consistency:** synchronize corresponding album and artist metadata/artwork safely. Album-title romanisation is deferred until a single canonical album-level proposal can update every track tag and catalogue record together, preserving folder identity and Navidrome grouping; do not rename album folders or rewrite individual tracks independently.
13. **Broader Music Management and presentation improvements:** complete curation, editing, bulk actions, ratings/tags and user-selectable backgrounds.

Each package must include automated tests where practical. Runtime verification against the user's ZimaOS/Navidrome environment remains a separate requirement and must not be inferred from CI success.

---

## Phase 1 — Discovery and music acquisition

**Status: implementation largely present; provider and end-to-end runtime testing remains.**

### Implemented functionality identified in the repository

- ListenBrainz discovery support remains available.
- YouTube Music authenticated discovery and recommendation integration.
- Daily Jams, Weekly Jams and Weekly Exploration playlist experiences.
- Fresh Releases discovery.
- YouTube Music manual track search, including single and multiple queries.
- Reviewed search-result selection before acquisition.
- Similar-track checks against the existing library, with confirmation for potential matches.
- Search-result metadata preview and artwork selection.
- Custom artwork upload for search/download workflows.
- Romanisation, translation and manual metadata input support in the search flow.
- YouTube and Soulseek download paths.
- Lidarr integration for album acquisition.
- Existing Apple Music, ListenBrainz and Spotify playlist import paths.
- Playlist caching, artwork caching and scheduled refresh support.
- Metadata enrichment and tagging in the download pipeline, including release-aware MusicBrainz completeness checks: track numbers are required only when the matched release confirms multiple entries; disc numbers are required only when it confirms multiple discs. Unknown release structure does not make either position mandatory.
- BPM and ReplayGain processing/tagging support.
- Artist blacklist filtering.
- Links from supported discovery results to YouTube Music listings.

**2026-12-19 — Daily Jams must exclude tracks already in the curated library (high priority / planned):** Daily Jams has automatically downloaded multiple songs that were already present in the curated section. Fix the acquisition eligibility and duplicate-check path so a track already represented in the user's curated library is recognised before a Daily Jam item can enter the automatic download queue. The check must be tenant-scoped and use reliable identity matching (including appropriate title/artist normalisation and available MusicBrainz/ISRC identifiers), while avoiding false positives that would suppress genuinely different recordings or versions. Apply the same protection consistently to scheduled/automatic Daily Jam downloads and any retry or refresh path; do not rely only on a UI warning or on filesystem-path equality. Add regression tests proving that curated tracks are skipped, non-curated tracks follow the intended existing policy, distinct versions remain eligible where appropriate, and one tenant's library cannot affect another tenant's recommendations. Record a clear skipped/already-in-library outcome in the activity output so the user can see why an item was not downloaded. Verify against a representative curated library and the live Daily Jams workflow before marking complete.

**Status:** High-priority bug fix recorded; root cause and implementation are not yet verified.


### Runtime test checklist

- [ ] Verify ListenBrainz playlist-based discovery with a real account.
- [ ] Verify ListenBrainz API-based discovery.
- [ ] Verify YouTube Music authentication, recommendation retrieval and persistence after restart.
- [ ] Verify configurable recommendation rows and optional Dutch music filtering.
- [ ] Verify Daily Jams, Weekly Jams and Weekly Exploration generation and presentation.
- [ ] Verify Fresh Releases matching and acquisition.
- [ ] Verify Apple Music playlist importing.
- [ ] Verify ListenBrainz playlist importing.
- [ ] Verify existing Spotify playlist importing.
- [ ] Verify scheduled custom-playlist refresh and replacement behaviour.
- [x] Runtime-tested YouTube downloads from a single-track search with four selected results in one acquisition run (DEMON'S SHOT, PSYCHO, Saitei Kaiwai and Bansanka); all four downloads completed and were tagged. One YouTube Music authentication failure recovered on retry. MusicBrainz missing-tag enrichment checked all four but enriched none in this run.
- [ ] Verify Soulseek downloads.
- [ ] Verify Soulseek downloads.
- [x] Fix the cyclic-object-value error on Download by preventing the React click event from being passed as the confirmation argument; the button now passes an explicit boolean and the API helper strictly serializes the confirmation flag as a boolean. Runtime confirmation on the deployed frontend remains pending.
- [x] Remove the inert Back button from Find Tracks.
- [x] Add “Clear previous results” beside the preserved-selections notice in single- and multi-search; clear result cards without clearing selected tracks or their review/download panel.
- [ ] Runtime-test the Download fix, removed Back button and clear-results behaviour in both search modes.
- [ ] Verify Lidarr album acquisition.
- [ ] **Pending ZimaOS deployment — verify cross-user duplicate isolation at runtime.** This has NOT been tested yet because the updated integrated image has not been deployed to the isolated ZimaOS test installation. After updating that installation, download a track into User A's library, then request the same track as User B and confirm User B is still allowed to download their own copy. Request it again as User B and confirm it is then detected in User B's own library. Also verify neither user's lookup exposes the other user's file. Do not mark complete based on unit tests or CI alone.
- [x] Add regression coverage proving a tenant can download a track found only in another tenant's library, and that tenant lookups fail closed when their music root is missing (including MPD directory validation).
- [ ] Verify metadata enrichment and artwork embedding on representative audio formats.
- [ ] Runtime-verify ambiguous YouTube Music artist credits before download: confirm the review badge appears beside the per-track download status when neither the combined credit nor all proposed components can be verified.
- [x] Add fixture-based JSON-unmarshal coverage for a multi-disc MusicBrainz release, including a recording on disc 2 and its per-medium track count.
- [x] Add coverage for the MusicBrainz track-number string fallback when `position` is absent, and ensure unmatched recordings do not inherit another track's positions.
- [ ] Verify MusicBrainz completeness handling for single-track/single-disc, multi-track, multi-disc and unknown release structures against real lookup results.
- [x] Runtime-tested BPM detection and ReplayGain tagging on all four tracks in the single-search multi-download run.

- [ ] Verify playlist publishing and synchronization with the connected music server, especially Navidrome/Subsonic.

### Outstanding / deferred

- Navidrome/Subsonic playlist synchronization requires a dedicated end-to-end verification pass; do not mark it complete based only on the presence of playlist-related code.
- New Spotify discovery integration is deferred. Preserve existing Spotify playlist import functionality.
- Avoid expanding Soulseek and Lidarr functionality without a demonstrated need.

## Phase 2 — Multi-user architecture, provisioning and onboarding

**Status: core implementation and automated coverage present; complete ZimaOS runtime journey remains unverified.**

### Implemented functionality identified in the repository

- First-launch administrator creation and authentication.
- Administrator/user separation and administrator management functions.
- Ordinary-user creation and provisioning workflow.
- User activation and deactivation handling.
- Provisioning status tracking and recoverable provisioning steps.
- Temporary-password and first-login password-change handling.
- Per-user tenant identity and session-based tenant resolution.
- Separate tenant MariaDB databases.
- Separate tenant database write and read-only accounts.
- Encrypted tenant database credentials.
- Separate tenant data and music roots.
- Automatic personal music directory setup, including curated and non-curated areas.
- Tenant-specific configuration, cache, logs and background-job tags/ownership.
- Restrictions intended to prevent one tenant accessing another tenant's resources.
- Initial verified tenant database backup during provisioning.

### Runtime test checklist

Use a completely fresh, isolated test installation and fresh test data. Do not reuse or alter either existing production Explo installation.

- [ ] Start with an empty first-run environment.
- [ ] Create the first administrator.
- [ ] Confirm the administrator does not receive an ordinary user's personal tenant/music environment.
- [ ] Create an ordinary user through the administrator interface.
- [ ] Verify provisioning completes and status is accurate.
- [ ] Log in as the ordinary user and complete the personal setup flow.
- [ ] Verify personal music directories are created automatically.
- [ ] Create a second ordinary user and verify a separate database, data root and music root.
- [ ] Verify users cannot access one another's music, settings, credentials, database records, cache, logs or jobs.
- [ ] Verify ordinary users cannot access administrator-only functions.
- [ ] Restart the application and verify account, configuration and data persistence.
- [ ] Verify tenant background jobs are restored and remain isolated.
- [ ] Disable one account and verify access is blocked without disrupting another account.
- [ ] Re-enable the account and verify its existing data remains available.
- [ ] Exercise provisioning failure and safe retry/recovery.
- [ ] Verify no setup operation changes the other production Explo installations.

### Documentation follow-up

Updated docs/MULTI_USER_RUNTIME_TEST.md to describe automatic per-user music-directory creation and the integrated image. The isolated ZimaOS template now uses the integrated image, host port 7292, and the explicit `explo-test` Navidrome music directory, independent of ZimaOS's generated internal AppID. Actual first-run, permissions, persistence and isolation checks remain pending on the ZimaOS server.

## Phase 3 — Metadata repair and library integrity

**Status: implementation present; real-library and media-format testing remains.**

### Implemented functionality identified in the repository

- Existing-track metadata repair suggestions using the enrichment/metadata lookup pipeline.
- Metadata preview before applying a proposed repair.
- Manual metadata repair input and preview, including direct assignment of MusicBrainz track/recording and artist MBIDs.
- Apply, accept and restore/reject repair workflow.
- Backup and verification safeguards around metadata repair.
- Checks intended to detect changes/conflicts to a source file during repair.
- Artwork suggestions from supported metadata/artwork providers.
- Custom artwork upload and artwork proposal workflow.
- Artwork backup and restoration path.
- Tenant-safe private music-folder browser for repair workflows; it lists folders and supported audio files using Unicode-preserving, tenant-relative paths and rejects symlinks/path escapes.
- Separate single-track and album repair modes. Album mode previews provider metadata per track and previews shared album-level tag edits for every track before individual apply/accept/restore decisions.
- Album artwork proposals explicitly target the selected album root's folder-level cover image, even for MP3/FLAC, keeping Navidrome album artwork separate from per-track embedded artwork and out of nested disc subfolders.
- Original-language title preservation with romanised and translated alternatives in the search/metadata workflow.
- Read-only library integrity scanning.
- Detection/reporting for missing metadata and artwork, low-resolution/unreadable artwork, exact duplicates and potential similar recordings.
- Optional fingerprint-based matching when the required fingerprint utility is available.

The integrity scanner is intended to report findings, not automatically delete, move or rewrite files.

### Planned improvements

**Artist artwork integrity and URL-based artwork input**

- [ ] Extend the integrity scan to identify indexed artists that have no artist artwork. Show these findings in Metadata Repair's Attention Required section at the lowest priority: after all other repair attention items, but immediately before duplicate-detection findings.
- [ ] Allow artwork for individual tracks, albums and artists to be supplied by an image URL as well as by provider lookup or local upload. Fetch and validate the remote response as an actual supported image, enforce reasonable size/type limits, and protect the server-side fetch against unsafe destinations, redirects and local-network access. Preserve the existing preview, backup, apply, accept and restore safeguards.
- [ ] Test valid image URLs, unsupported content, expired/unreachable URLs, oversized images and unsafe URL/redirect attempts for all three artwork scopes.

**Navidrome-compatible artist metadata and artwork enrichment (planned)**

- [ ] Align Explo's automatic artist-information enrichment with Navidrome's configured metadata-agent sources and priority order, so both applications resolve artist information consistently. Before implementation, verify the current Navidrome `ND_AGENTS` defaults and supported agent behaviour against the version being targeted; do not rely on an assumed provider order.
- [ ] Support the relevant Navidrome-compatible artist metadata sources, including Deezer and ListenBrainz, and optional sources such as Last.fm when enabled/configured in Navidrome. Preserve a configurable provider chain and fall back to the next configured source when a provider has no usable result.
- [ ] Reuse MusicBrainz artist MBIDs for identity matching wherever available, while handling missing IDs and ambiguous matches safely; do not merge artists solely on a name match.
- [ ] Respect Navidrome-style local artwork priority and existing user choices: existing local artist artwork and manually supplied artwork must not be silently overwritten by automatic remote enrichment.
- [ ] Keep automatic enrichment narrowly scoped to missing artist artwork/information required for artwork presentation. Do not automatically rewrite biographies or other artist metadata; broader artist metadata changes require an explicit user-initiated repair.
- [ ] Test provider ordering/fallback, missing and ambiguous artist identities, unavailable providers, existing local artwork, manually supplied artwork, and consistency with the configured Navidrome agent settings.

**Incremental Attention Required updates (planned)**

- [ ] After applying a repair to an individual track, album or artist, update only the affected finding(s) in Attention Required. Remove or resolve a finding only when the corresponding issue is verified as fixed.
- [ ] Preserve every unrelated outstanding finding, its status and context; applying one repair must not clear the whole Attention Required section or require the user to run the full scan again.
- [ ] Refresh the repaired entity's relevant metadata/artwork state and any dependent findings. If the repair fails or introduces a new issue, show that result on the relevant card rather than silently dropping it.
- [ ] Use a targeted recheck for the affected entity when the repair result cannot be established directly. Reserve a full library rescan for an explicit user request or a genuine invalidation of the scan results.
- [ ] Verify incremental updates for track, album and artist repairs, including multiple outstanding findings, failed repairs, restore operations and navigation away from/return to Metadata Repair.

**Metadata Repair workflow improvements (planned)**

- [ ] Add a dedicated Metadata Repair output log using the same presentation and interaction design as Find Tracks, but with fully separate entries and history.
- [ ] Ensure artwork lookup and repair actions display their confirmations, warnings and errors in the relevant track/album/artist card rather than failing silently.
- [ ] Add a clear-selection action to the folder browser so the currently selected folder or track can be deselected without leaving the browser.
- [ ] Add artist artwork search and custom-upload controls to Artist Metadata Repair.
- [ ] Automatically attempt artist artwork lookup when downloading a track by an artist who is not yet indexed. Do not automatically enrich or overwrite other artist metadata; leave those fields to Navidrome's existing autofill behaviour unless the user explicitly repairs them.

### Runtime test checklist

- [ ] Run a scan against a representative real music library.
- [ ] Verify missing metadata detection.
- [ ] Verify missing, unreadable and low-resolution artwork detection.
- [ ] Verify exact duplicate detection.
- [ ] Verify potential similar-track reporting and confidence distinctions.
- [ ] Verify fingerprint matching when the optional dependency is installed.
- [ ] Repair an existing track using a suggested metadata match.
- [ ] Manually correct metadata.
- [ ] Browse nested folders and select tracks with Japanese, Chinese and other non-Latin names; verify paths remain tenant-relative and no other tenant's folders are visible.
- [ ] Verify album mode enumerates all audio tracks in an album folder, including nested disc folders.
- [ ] Verify album metadata lookup creates per-track previews and that each track can be independently applied, accepted or restored.
- [ ] Verify manual album-level metadata edits preview on every track without overwriting individual titles, artists, track numbers or disc numbers.
- [ ] Verify album artwork is written as folder-level cover.jpg (or existing supported cover filename) for MP3/FLAC as well as folder-artwork formats, while embedded per-track artwork remains unchanged.
- [ ] Verify album artwork preview, apply, accept and restore at the selected album root, including albums with nested disc folders, replacement of an existing cover and conflict handling.
- [x] Add unit coverage for manual MusicBrainz track/recording and artist MBID UUID validation and standard tag-name mapping.
- [ ] Manually assign a MusicBrainz track/recording MBID and/or artist MBID; verify UUID validation, preview, apply, accept and restore behaviour, and confirm the standard MUSICBRAINZ_TRACKID and MUSICBRAINZ_ARTISTID tags are written correctly on real files.
- [x] Runtime-verified high-resolution cover-art retrieval and display; confirmed working successfully.
- [x] Add a separate **Find YouTube Music artwork** button beside **Find MusicBrainz artwork** for track artwork findings. Search using the file's title/artist/album, show the YouTube Music cover as a separate reviewable suggestion, and reuse the existing safe preview/apply/accept/restore flow without automatic replacement. Automated validation and runtime acceptance are pending.
- [ ] Replace artwork using a provider suggestion.
- [ ] Replace artwork using an uploaded image.
- [ ] Test embedded artwork on MP3 and FLAC.
- [ ] Test folder-artwork handling for formats where embedded artwork is unsuitable or unsupported, including representative Opus/Ogg/WAV files.
- [ ] Test Japanese and Chinese metadata while preserving original script.
- [ ] Reject a proposed repair and restore the original.
- [ ] Verify the backup remains available until the repair is accepted.
- [ ] Simulate a failed operation and verify the original file remains intact.
- [ ] Verify that a file changed externally during the workflow is not silently overwritten.

## Phase 4 — Music Management

**Status: catalogue browse/inspection, expanded metadata indexing, MusicBrainz-backed artist-credit review and manual MusicBrainz identifier assignment are implemented in code; automated and runtime verification remains pending. Broader editing and curation capabilities remain incomplete.**

**Frontend state correction (2026-12-15):** the successful-login path now refreshes the tenant-mode flag from the authenticated account's provisioning state. This prevents Music Management from being incorrectly hidden when the app was first opened while logged out and the user subsequently signs in. Runtime confirmation after deploying the updated image remains required.

### Implemented functionality identified in the repository

- Tenant music-catalogue schema and migrations.
- Catalogue indexing for tracks, albums and artists.
- Versioned tenant migration 000002 adds normalized translation/date/genre/ISRC/media/track-disc-total/MusicBrainz fields, artist-credit review state, and full ffprobe metadata JSON for tracks and albums.
- Existing catalogue entries with no stored raw metadata are automatically re-indexed on the next scan even when file size and modification time have not changed.
- Track detail API returns normalized metadata, ordered track/album artist-role credits, and the complete stored ffprobe format/stream metadata, including all tags captured by ffprobe. The expanded UI renders the full ffprobe payload in a scrollable, formatted metadata panel.
- Album and track translated title/romanization fields are indexed when the corresponding tags are present.
- Ambiguous artist credits are checked against MusicBrainz: exact combined artist match takes precedence (so MYTH & ROID remains one artist when verified); otherwise separator-delimited component artists must each be verified before splitting. Unresolved or unavailable checks preserve the original credit and set a persistent review flag/reason.
- Music Management track rows and details show an “Artist credit needs review” warning for flagged credits.
- Track detail repair controls allow manual MusicBrainz track/recording MBID and artist MBID assignment through the existing preview/apply/accept/restore workflow; accepted IDs are synced into catalogue columns immediately.
- The standard MusicBrainz `MUSICBRAINZ_TRACKID` tag is indexed as both the track identifier and recording MBID, so scrobbling consumers can use the recording identifier.
- Relationships between tracks, albums and artists.
- File path and hash information in the catalogue.
- Catalogue browsing endpoints and UI.
- Tracks, Albums and Artists views.
- Catalogue search and paginated browsing.
- All, Curated and Non-curated scopes/filters.
- Track, album and artist detail/inspection views.
- Compact track-detail summary showing title/available translation, main artist and only distinct additional credits, album/available translation, duration and curation status; all other fields returned by the catalogue detail API are placed behind an expandable metadata section.
- Catalogue scan status/progress.
- BPM and ReplayGain information in detail-oriented views rather than cluttering the main lists.

### Planned functionality still to implement or verify

- [ ] Curate and un-curate individual tracks.
- [ ] Curate and un-curate albums.
- [ ] Define and implement artist-level curation behaviour where appropriate.
- [ ] Edit existing track metadata from Music Management.
- [ ] Edit album metadata.
- [ ] Edit artist metadata.
- [ ] Replace existing artwork from Music Management.
- [ ] Ratings and favourites.
- [ ] User-defined tags.
- [ ] Bulk metadata operations.
- [ ] Bulk curation operations.
- [ ] Bulk artwork operations.
- [ ] Better handling of missing, moved or unavailable catalogue entries.
- [ ] Reliable catalogue updates after files are renamed, moved, added, removed or modified.
- [ ] Ensure Music Management actions use the same safe metadata/artwork backup and restore pipeline as the repair workflow.

### Runtime test checklist

- [ ] Index a real library and compare the catalogue with the files on disk.
- [ ] Verify track/album/artist relationships.
- [ ] Verify All, Curated and Non-curated views.
- [ ] Verify search, pagination and detail views.
- [ ] Verify artist-credit review badges and warning reasons on track rows and detail popups.
- [x] Add deterministic unit tests for combined artist-name preservation, verified component fallback, unresolved artist components, featured artists and preservation of YouTube Music's original artist-array boundaries.
- [x] Add scanner test coverage for standard MUSICBRAINZ_TRACKID and MUSICBRAINZ_ARTISTID extraction, including preference for the standard track MBID over a nonstandard recording-ID alias.
- [x] Execute the newly added artist-credit, scanner and metadata-repair unit tests; `go test ./...` passed on integrated commit `45796954585f3c118d5ca3e7b1b07bdb21f3888c`.
- [ ] Verify manual MusicBrainz track/recording and artist ID editing from track details, including preview, apply, accept, restore, catalogue synchronization and persistence across a subsequent scan.
- [ ] Verify BPM and ReplayGain details.
- [ ] Verify compact track metadata summary, conditional display of distinct artist credits, translated fields when populated, and expansion of all additional metadata.
- [x] Expand catalogue persistence/API coverage for translated title/album, artist translations, track/disc totals, dates, genres, ISRCs, media, MusicBrainz identifiers, artist-credit review state and full ffprobe metadata JSON.
- [ ] Verify migration 000002 upgrades an existing version-1 tenant database without data loss and that unchanged existing files are re-indexed to populate the new fields.
- [ ] Verify the expanded detail view displays all available normalized fields and the complete ffprobe metadata/tag payload on representative MP3, FLAC, Opus/Ogg, M4A and WAV files.
- [ ] Verify MusicBrainz artist-credit handling with live lookups: MYTH & ROID as one artist; a true two-artist ampersand credit; feat./featuring/ft.; with; comma/plus separators; and unavailable/unmatched artist results.
- [ ] Verify unresolved credits preserve the original text, display the persistent review badge/reason, and can be found during a follow-up integrity check or manually repaired.
- [ ] Verify catalogue behaviour after adding, removing, moving and modifying files.
- [ ] After implementation, verify every edit/curation/bulk action against actual files and catalogue state.

## Phase 5 — Playlist management and discovery review

**Status: playlist import/cache/refresh and manual search workflows present; unified review and saved-playlist behaviour need further work and testing.**

### Implemented functionality identified in the repository

- Built-in discovery playlist presentation and caching.
- Custom playlist metadata storage.
- Apple Music playlist import.
- Spotify playlist import.
- ListenBrainz playlist import.
- Custom playlist artwork caching.
- Scheduled refresh jobs for custom playlists.
- Manual YouTube Music search for one or multiple tracks.
- Search-result metadata and artwork review.
- Similar-track warnings before acquisition.
- **Search-flow UX fixes implemented (2026-12-15; automated/runtime verification pending):** removed the non-functional Back button from Find Tracks; added a clear-previous-results control beside the “Search results added. Your previous selections have been kept.” notice in both single- and multi-search modes. Clearing result cards preserves selected tracks and keeps the selected-track review/download panel visible.
- Reviewed search downloads enter the normal download workflow.

### Discovery and display defaults (planned)

- [ ] When no user override is present, default the ListenBrainz cover-art size setting to its highest available preset.
- [ ] When no user override is present, default the YouTube Music home-row count to at least 10.
- [ ] Verify these defaults apply to fresh installations and unset settings without overwriting explicit existing user preferences.

### Remaining work

**Download format consistency and quality-aware FLAC alternatives (planned)**

- [ ] Make the configured downloaded-audio format apply consistently across every supported download backend. MP3 remains the default preferred format; the backend must not silently ignore or override the user's setting.
- [ ] Verify the actual downloaded container and codec rather than trusting the requested extension or filename.
- [ ] When a lossless FLAC source is available, compare its source/provenance and quality with the normal preferred-format result. Offer FLAC only when it represents a meaningful quality improvement, not when it is merely a lossless re-encoding of an already-lossy source.
- [ ] If a worthwhile FLAC alternative is found, prompt the user to choose between FLAC and their configured preferred format (currently MP3 by default) before acquisition.
- [ ] Keep this choice local to the individual download; selecting FLAC must not change the global preferred-format setting. If no worthwhile FLAC alternative exists, proceed using the configured preferred format.
- [ ] Test format enforcement, actual file detection, source-quality comparisons, both prompt choices, fallback behaviour and preservation of the global setting across every supported downloader.

**Manual track-search fixes (implemented 2026-12-15; automated/runtime verification pending)**

- [x] Fix the immediate cyclic-object-value error on Download. Root cause: React passes the click event to an event handler assigned directly as `onClick={handleDownload}`; the handler treated that event object as the `confirmPotentialMatches` flag and included it in `JSON.stringify`. The Download button now calls the handler with an explicit boolean, and the API helper independently coerces the confirmation field to a strict boolean before serialization.
- [x] Remove the non-functional Back button from the Find Tracks menu.
- [x] Add a “Clear previous results” button beside the preserved-selections notice in both single- and multi-search modes.
- [x] Clearing results removes the result cards but deliberately retains selected tracks, their options and the selected-track review/download panel.
- [x] Run the frontend production build and relevant automated checks on integrated commit `45796954585f3c118d5ca3e7b1b07bdb21f3888c`.
- [ ] Runtime-test downloading one and multiple selected tracks, including the similar-track confirmation path.
- [ ] Runtime-test clearing previous results in both search modes and confirm selected tracks remain available for review and download.

**Saved Jams and playlist persistence**

- [ ] Verify Saved Jams behaviour and persistence across restarts.
- [ ] Preserve previous Daily Jams and Weekly Jams as intended.
- [ ] Ensure refreshes do not unintentionally destroy saved playlists.
- [ ] Improve playlist history and management.

**Unified discovery review**

- [ ] Design a unified discovery review dashboard.
- [ ] Present recommendations from supported discovery providers consistently.
- [ ] Allow users to approve or reject individual recommendations.
- [ ] Feed manual search results into a consistent review/acquisition flow where appropriate.
- [ ] Provide the planned daily approval queue.
- [ ] Keep acquisition behind explicit approval rather than automatically downloading unreviewed recommendations.

**Navidrome/Subsonic**

- [ ] Verify playlist creation.
- [ ] Verify updates to existing playlists.
- [ ] Verify replacement behaviour.
- [ ] Verify playlist artwork publishing.
- [ ] Verify saved playlist preservation.
- [ ] Provide useful synchronization status and error reporting.

The unified approval queue was deliberately deferred until the existing discovery, download and playlist flows have been tested. Do not treat it as a prerequisite for the current runtime testing.

**Current verification boundary:** GitHub Actions run [49520290458](https://github.com/t9511891-star/Explo/actions/runs/49520290458) was triggered by the integration push. On integrated commit `45796954585f3c118d5ca3e7b1b07bdb21f3888c`, the full Go test suite, frontend production build, general Docker image build, integrated Docker image build, ZimaOS Compose validation, MariaDB bootstrap and tenant read/write privilege checks passed. The publish-integrated-image job is tracked separately and its success plus registry tag/digest must be confirmed before updating ZimaOS. The separate Latest Release lint workflow passed with zero findings on application commit `f4c04c24569a2d9adf0b8d9ab04a05c4829f80a8` (run 49517530774); only roadmap documentation changed between that tested code commit and the integrated merge. No real ZimaOS deployment or music-library runtime acceptance has been performed.

## Phase 6 — Deployment, reliability and multi-instance operation

**Status: integrated ZimaOS test template and runtime documentation aligned; actual server deployment and reliability verification remain.**

### Implemented functionality identified in the repository

- Docker image build.
- Multi-user Compose deployment template.
- MariaDB 11.4.14 service configuration.
- Persistent MariaDB storage.
- Persistent application configuration and data paths.
- Secrets/bootstrap initialization and persistent secret storage.
- Restricted database provisioning account.
- Tenant database provisioning validation in CI.
- Integrated image publishing workflow for supported architectures.
- Existing Helm chart material in the repository.

### Remaining work

- [x] Update docker-compose.multi-user.yaml to use ghcr.io/t9511891-star/explo:integrated-phase3-music-management, host port 7292, and the explicit `/media/Internal HDD-Storage/Navidrome/explo-test` music path (independent of ZimaOS's generated AppID).
- [x] Update the multi-user runtime test documentation for automatic music-folder provisioning and current persistent paths.
- [ ] Perform a clean installation with a new isolated AppID.
- [ ] Verify restart behaviour for Explo and MariaDB.
- [ ] Verify database, configuration, music and secret persistence.
- [ ] Verify image update behaviour and database migrations.
- [ ] Verify recovery after application-container failure.
- [ ] Verify recovery after MariaDB failure.
- [ ] Verify one tenant's failure does not disrupt another tenant.
- [ ] Verify scheduled jobs recover after restart.
- [ ] Test on the actual ZimaOS server.
- [ ] Confirm the test deployment does not interfere with existing production Explo instances.
- [ ] Make running multiple independent Explo installations straightforward through separate AppIDs, ports, paths and secrets.

Multi-user support inside one Explo deployment and multiple independent Explo deployments are separate requirements. Preserve both.

## Phase 7 — MariaDB catalogue operations and backup/recovery

**Status: tenant database/catalogue foundation and initial verified backup implementation present; complete operational backup policy and restore validation remain.**

### Implemented functionality identified in the repository

- Separate control-plane database.
- Separate tenant catalogue databases.
- Tenant-specific write and read-only database accounts.
- Encrypted tenant database credentials.
- Tenant migrations and initial music catalogue schema.
- Track, album, artist and playlist catalogue structures.
- Catalogue scan-related records.
- Initial verified tenant database backup during provisioning.
- Current backup copy and timestamped backup snapshots in the backup implementation.
- Age-based snapshot pruning support.

### Remaining work

- [ ] Verify catalogue consistency over repeated scans.
- [ ] Improve/verify stable identity handling when tracks are moved or renamed.
- [ ] Verify recovery after interrupted scans.
- [ ] Verify schema migration behaviour during application upgrades.
- [ ] Test restoring a tenant database from a backup.
- [ ] Test recovery after an interrupted or failed restore.
- [ ] Verify backup isolation between tenants and independent installations.
- [ ] Implement and verify the final scheduled backup and retention policy.

### Required backup policy

The agreed target policy is:

| Item | Target |
|---|---|
| Current backup | Updated hourly |
| Weekly snapshots | Retain five |
| Verification | Verify backups and demonstrate restoration |
| Rotation | Safely remove old snapshots |
| Failure handling | Preserve the last known-good backup |
| Isolation | Keep each tenant/installation's backup data separate |

The repository currently has initial verified backup and snapshot/retention mechanisms, but the inspected implementation does not by itself establish that the full hourly schedule and five-weekly-snapshot policy are complete. Treat those as outstanding until scheduling, retention and restore tests prove them.

Tenant database backups are written beneath the isolated AppData mount at data/users/<user-id>/backups/ (for AppID explo-test: /DATA/AppData/explo-test/data/users/<user-id>/backups/). The separate music mount is not the database-backup destination.

A backup is not considered reliable merely because a dump file exists. Successful restoration is the acceptance criterion.

## Phase 8 — Final integration, regression and release acceptance

**Status: future milestone.**

- [ ] Review all phases for regressions.
- [ ] Verify all implemented features exist together on one integrated branch.
- [ ] Verify the branch contains the complete history/features of the previous integrated baseline.
- [ ] Test clean first installation.
- [ ] Test complete administrator and multi-user onboarding.
- [ ] Test discovery and downloads.
- [ ] Test playlist import, refresh, preservation and synchronization.
- [ ] Test metadata repair and restoration.
- [ ] Test library integrity scanning.
- [ ] Test Music Management browsing and all implemented editing/curation features.
- [ ] Test backup, restore and recovery.
- [ ] Test application upgrades and database migrations.
- [ ] Review configuration defaults and secret handling.
- [ ] Review tenant isolation and authorization boundaries.
- [ ] Remove obsolete setup paths and misleading documentation.
- [ ] Verify final ZimaOS Compose template and published image.
- [ ] Produce final installation, upgrade and recovery instructions.

Release readiness requires both automated checks and documented runtime acceptance tests. Passing CI alone is insufficient.

---

## Deliberate project constraints and exclusions

These constraints remain in force unless explicitly changed:

- Existing production Explo installations must remain untouched during development and testing. Use a fresh isolated deployment.
- New phase branches must be based on the complete previous integrated branch; never start a phase from an older branch that omits completed work.
- Metadata and artwork repairs must be review-first. Do not silently overwrite existing user data.
- Preserve backups until the user accepts a repair; restore safely on rejection or failure.
- Duplicate detection must be conservative. Never automatically delete suspected duplicates.
- Preserve original Japanese and Chinese text when adding romanised or translated metadata.
- Audio files remain on disk; MariaDB stores catalogue and management information rather than replacing the audio library.
- Discovery acquisition should use the planned explicit review/approval workflow.
- New Spotify discovery integration is deferred; preserve existing Spotify playlist import.
- Avoid unnecessary expansion of Soulseek and Lidarr integrations.
- Do not introduce a floating MariaDB latest tag. Keep the tested version pinned and change it deliberately.

## Consolidated status

| Phase | Subject | Repository status | Main remaining milestone |
|---|---|---|---|
| 1 | Discovery and acquisition | Implemented, runtime testing pending; search UX and artist-credit safeguards added | Provider, download, search-results UX and playlist-sync testing |
| 2 | Multi-user and onboarding | Core implementation present | Full fresh ZimaOS user-flow and isolation testing |
| 3 | Metadata repair and integrity | Implementation present; single/album repair and tenant-safe browser added | Execute new tests, then real-library, album, Unicode-path and media-format testing |
| 4 | Music Management | Expanded catalogue metadata, artist-credit review, manual MBID repair and two-step tenant-scoped track deletion implemented; deletion CI/runtime verification pending | Execute tests; migration/reindex and live MusicBrainz/scrobbling verification; filename editing, curation and bulk actions |
| 5 | Playlists and discovery review | Partial | Saved Jams, approval workflow and Navidrome verification |
| 6 | Deployment and reliability | Partial | Isolated ZimaOS deployment, persistence, recovery and multi-instance validation |
| 7 | MariaDB and backups | Partial | Scheduled policy, retention and restore validation |
| 8 | Final release | Future | Full regression and acceptance testing |

## Immediate next actions

1. [x] Run the full Go test suite, frontend production build, Docker image build, ZimaOS Compose/MariaDB validation and golangci-lint for the current fix branch; all passed in CI. Runtime acceptance testing remains separate.
2. Runtime-test search downloads, similar-track confirmation and clear-results behaviour in both search modes.
3. Deploy only as a new isolated ZimaOS AppID (suggested: explo-test) and verify its health checks.
4. Complete first-administrator creation, ordinary-user provisioning and two-user isolation tests.
5. Verify music-folder permissions, backup location, restarts and persistence without touching production installations.
6. Test catalogue migration/reindexing, artist-credit verification, manual MBID repair and ListenBrainz scrobbling against representative real files.
7. Record runtime results here before expanding the next feature set.

---

## Change log

- **2026-12-16 — Fix automatic YouTube Music romanisation title corruption.** Root cause confirmed: Find Tracks automatically populated the optional title/artist suffix when a result was selected, when details were opened, and after the MusicBrainz preview loaded. The download request then persisted that suffix as though the user had approved it; the CLI reconstructed it into the primary title and filename. The romanisation helper also processed mixed-script provider titles wholesale, duplicating an existing Latin rendering. Removed all implicit suffix selection so alternatives remain disabled until the user explicitly chooses them. When a provider title contains an exact romanisation of its original-script prefix (for example, `オトノケ - Otonoke`), the search normalizer now separates that verified suffix into the optional romanisation field and leaves the original-script title as the primary title; unmatched translations or qualifiers remain intact. Added Python regression tests for mixed-script titles, Japanese-only romanisation, exact provider-suffix separation and preservation of non-matching suffixes. Added server-side approval flags and validation so an alternative cannot enter the temporary download queue or become the primary title unless the request explicitly marks it approved; the CLI also ignores unapproved cached suffixes. Added Go regression coverage for rejection of unapproved alternatives. Frontend build, Python tests, Go tests, lint, Docker build and runtime verification are pending.


- **2026-12-16 — Align artist enrichment with Navidrome and preserve Attention Required results after repairs.** Planned Navidrome-compatible artist metadata/artwork enrichment using the same configured metadata-agent sources and priority order (verify the target Navidrome version's actual defaults before implementation), MusicBrainz MBID-based identity matching, safe provider fallback, preservation of local/manual artwork, and no automatic overwrite of broader artist metadata. Also planned incremental Attention Required updates after track, album or artist repairs: update only affected findings, retain unrelated findings and their context, and avoid requiring a full rescan after each repair. No application behaviour is changed by this roadmap update.


- **2026-12-16 — Record artwork integrity, URL input and discovery defaults.** Planned artist-without-art findings in Metadata Repair at the lowest attention priority (immediately above duplicate detection); URL-based artwork input for tracks, albums and artists with image validation, size/type limits and server-side request protections; a highest-preset default for ListenBrainz cover-art size; and a YouTube Music home-row default of at least 10. Defaults must preserve explicit existing user settings. No application behaviour is changed by this roadmap update.

- **2026-12-16 — Plan consistent download formats and quality-aware FLAC alternatives.** Record the requirement to enforce the configured audio format consistently across all supported download backends (MP3 remains the default), verify the actual downloaded container/codec, and detect when a genuinely lossless FLAC source is a meaningful improvement over the preferred-format result. When such an alternative exists, prompt for a per-download choice between FLAC and the configured preferred format; do not offer FLAC when it only re-encodes lossy audio, and do not change the global preference after a one-off FLAC choice. Implementation and tests are planned; no download behaviour is changed by this roadmap entry.

- **2026-12-16 — Add single-track and album metadata-repair workflows.** Added a tenant-scoped folder browser that lists directories and supported audio files with Unicode filenames and relative paths; the UI now offers separate Single track and Album modes instead of requiring manually typed paths. Album mode prepares provider metadata proposals per track, previews shared album-level tag changes on each track while preserving per-track title/artist/track/disc values, and provides album artwork lookup/upload with a dedicated proposal path targeting the selected album root, including when tracks live in nested disc folders, even for MP3/FLAC. Album artwork uses the existing proposal backup, conflict detection, apply, accept and restore machinery, keeping the album cover separate from embedded track art. Added regression coverage asserting album art proposals target folder artwork for MP3 and that nested-disc tracks write album art at the selected album root, with apply/restore coverage. Automated execution, frontend build, lint and browser/runtime testing remain pending.

- **2026-12-16 — Rework Find Tracks and metadata-repair navigation and feedback.** Added mutually exclusive Find Tracks / Metadata Repair subviews; removed the redundant Search music page heading; moved ReplayGain analysis into Metadata Repair above the integrity scan; replaced the browser confirmation with a green in-page two-click confirmation that cancels on outside interaction; moved track-specific metadata and artwork repair errors into their corresponding integrity cards; reordered artwork attention above metadata attention; and made both attention sections independently collapsible. Validation passed on commit `9e799d47c43204530f6351a85a79a564400f9561`: frontend production build, full Go test suite, Docker image build, ZimaOS Compose/MariaDB bootstrap and tenant-privilege checks, and golangci-lint. Browser-level interaction testing remains pending.


- **2026-12-15 — Fix malformed catalogue upsert SQL.** Runtime logs exposed MariaDB error 1064 while saving an album. The album and track `INSERT ... ON DUPLICATE KEY UPDATE` statements both ended with an unintended apostrophe after `VALUES(metadata_json)`, leaving invalid SQL. Moved both statements into named constants, removed the stray quote, and added a regression test that checks both statements terminate at the final metadata assignment. Go/CI and a repeat scan against MariaDB are still required; do not mark runtime verification complete yet.

- **2026-12-15 — Verify high-resolution cover art.** Runtime testing confirmed that high-resolution cover art works correctly. Marked that specific verification complete; separate artwork-replacement and embedded-artwork format tests remain pending.

- **2026-12-15 — Clarify pending cross-user duplicate-isolation runtime test.** The updated integrated image has not yet been deployed to the isolated ZimaOS test installation, so the real two-user acquisition test is explicitly pending. After deployment, User A must download a track, User B must still be able to download the same track, and a subsequent User B request must be recognized in User B's own library; cross-user file visibility must also be checked. The successful four-track single-search download test does not verify this separate tenant-isolation behaviour.


- **2026-12-15 — Verify single-search multi-track YouTube acquisition.** Runtime test selected four results from the single-track search flow and queued them together. All four tracks downloaded successfully, YouTube Music metadata was applied, BPM values were detected and tagged, ReplayGain tags were written, and the download-only run completed with a library refresh. The initial Bansanka search encountered a transient YouTube Music browser-authentication failure but succeeded on retry. MusicBrainz missing-tag enrichment checked four tracks and enriched zero; that is recorded separately from successful YouTube Music metadata enrichment. This verifies the tested acquisition path, not all download providers or playlist synchronization.


- **2026-12-15 — Integrate search, metadata and Music Management improvements.** Merged PR #5 from `fix/search-download-and-results-ux` into `release/integrated-phase3-music-management` using a merge commit, preserving both the prior integrated release head and the full fix-branch history. The integration push triggered the integrated CI/publish workflow; Go tests, frontend build, Docker builds and ZimaOS/MariaDB bootstrap checks passed. Image publication and registry verification are tracked separately; runtime testing remains outstanding.

- **2026-12-15 — Go lint and regression validation clean.** The original 26 reported golangci-lint findings and 13 additional findings surfaced by successive reruns have been resolved. `Latest Release` lint run 49517530774 passed with no findings against application commit `f4c04c24569a2d9adf0b8d9ab04a05c4829f80a8`. Build-and-test run 49517530853 also passed on that commit: frontend production build, full Go test suite, Docker application image build, and ZimaOS Compose/MariaDB bootstrap and tenant-privilege validation all succeeded. Release publication and deployment jobs were skipped; no image was published and no deployment occurred. Temporary validation PR #4 was closed without merging.

- **2026-12-15 — Continue repository-wide lint cleanup.** A further pass found five remaining unchecked close/cleanup calls in catalogue handlers, similar-track queries and metadata-repair persistence/restore helpers. Updated those paths to handle close failures and report temporary-file cleanup failures. Final lint and regression runs are still pending.

- **2026-12-15 — Expand lint cleanup after the first rerun.** The first lint pass after addressing the original 26 findings surfaced eight additional unchecked cleanup/close calls and one De Morgan warning elsewhere in the package set. Fixed those too: catalogue detail query closes, catalogue file hashing, metadata/artwork temporary-file cleanup, MariaDB test-file cleanup and track-extension validation. A further lint run is required to confirm the full repository is clean.

- **2026-12-15 — Resolve reported Go lint findings.** Addressed the 17 `errcheck` findings by checking resource-close errors where they can be returned, reporting test cleanup failures, and making best-effort temporary-file cleanup explicit and logged. Reworked the UUID validation boolean expressions flagged by `staticcheck`, lowercased the Cover Art Archive error messages, and removed three unused declarations. Lint and regression validation are pending on the updated branch; do not treat the findings as cleared until the workflow passes.

- **2026-12-15 — Current-branch automated test suite passed after scanner assertion correction.** GitHub Actions run 49512826269 completed successfully against commit `e80ee81ce9a0964457ce3424696806eed49ab294`. The Node 20 frontend `npm ci` and production `npm run build` passed; the full Go `go test ./...` suite passed (including catalogue and metadata-repair packages, with MariaDB-backed integration tests enabled by the CI DSN); the Docker application image built successfully (its Dockerfile also runs `go test ./...`); and the ZimaOS Compose validation/bootstrap passed, including automatic secrets, MariaDB control database, restricted provisioner privileges and tenant read/write privilege checks. CI's disposable Compose test services were shut down. Separate `Latest Release` lint workflow failed: golangci-lint reported 26 findings (17 errcheck, 6 staticcheck, 3 unused) across the branch diff. Release/image-publish steps were skipped because this was a pull-request validation. No registry image was published and no deployment occurred.

- **2026-12-15 — First current-branch CI validation and scanner test correction.** Triggered the repository's existing pull-request validation against the current branch. Frontend production build passed. ZimaOS Compose validation, embedded bootstrap consistency, MariaDB control-database bootstrap, restricted provisioner privileges and tenant read/write privilege checks all passed; CI cleaned up its temporary MariaDB services. The Docker build's embedded `go test ./...` found one stale assertion in `TestParseAudioTagsExtractsBPMReplayGainAndMusicBrainz`: the test expected the legacy `musicbrainz_recordingid` value to override the standard `musicbrainz_trackid`, contrary to the intended standard-tag precedence and the dedicated new test. Updated that assertion to expect the standard track ID as the recording MBID. This correction has been committed; a fresh CI run on the updated head is required before considering Go tests or Docker build successful. The separate lint workflow reported 26 findings (17 unchecked close/remove errors, 6 staticcheck findings and 3 unused declarations) across the broader branch diff; lint is not clean and needs triage/fixes. No image was published and no deployment occurred.

- **2026-12-15 — Add manual MusicBrainz identifier assignment for scrobbling.** Expanded track details now provide separate editable MusicBrainz track/recording and artist MBID fields. The UI submits only fields explicitly edited by the user, so changing one identifier cannot unintentionally clear the other. The existing review-first metadata repair flow is reused: preview, apply, accept or restore; UUID validation is enforced; accepted identifiers are synchronized into the catalogue. Standard MusicBrainz track and artist tags are written for MP3, FLAC and Ogg/Vorbis-comment paths, and scanner extraction recognizes the standard `MUSICBRAINZ_TRACKID` as the recording MBID while preferring it over a nonstandard recording-ID alias. Added unit coverage for UUID validation, tag mapping and scanner extraction. Tests have not yet been executed; actual tag inspection and ListenBrainz scrobbling remain runtime acceptance items.

- **2026-12-15 — Harden artist-credit verification and catalogue metadata documentation.** Documented the combined-credit-first MusicBrainz lookup, component fallback, preservation of unresolved original credits, YouTube Music artist-array boundary handling, shared cached/rate-limited lookup, album-artist verification and review badges. Recorded migration 000002, normalized metadata fields, complete ffprobe metadata persistence, legacy-row reindexing and the expanded detail API. Automated test cases are present, but Go/frontend/DB migration execution and live MusicBrainz verification remain outstanding.

- **2026-12-15 — Add pre-download artist-credit verification and download status badge.** YouTube Music enrichment now checks separator-based artist names against MusicBrainz before acquisition. A verified combined artist name is accepted intact; only if that lookup fails are the proposed components checked. Featured artists are verified individually. If a component cannot be verified, the original credit is retained and a warning is emitted with the track/video identity; the manual-search UI displays a separate “Artist credit needs review” badge beside that track's download status. Added deterministic tests for combined artist acceptance, verified component fallback, unresolved components and featured artists. Live MusicBrainz and UI/runtime checks remain pending.

- **2026-12-15 — Expand catalogue metadata and add MusicBrainz artist-credit verification.** Added tenant schema migration 000002 for translated/romanized title and album fields, dates, genres, ISRCs, media, track/disc totals, MusicBrainz identifiers, persistent artist-credit review state and complete ffprobe metadata JSON. The scanner re-indexes legacy catalogue rows whose raw metadata is still empty. Track detail API exposes normalized fields and full ffprobe metadata; Music Management displays an artist-credit warning badge/reason; the compact track summary derives additional artist names from the ordered artist-role records so the main artist is not redundantly repeated. Ambiguous artist credits now use MusicBrainz exact-name verification before splitting: a verified combined name remains intact (including MYTH & ROID); otherwise all proposed component artists must verify before the split is accepted; when verified, the individual artist array and main-artist path identity are updated while the joined display/tag credit is preserved; the full joined credit is checked before trusting provider-split artist entries, and original YouTube Music artist-array boundaries are respected to avoid splitting punctuation inside a single artist name. If any proposed component remains unverified, the original joined credit is retained. The same combined-first verification is applied to album-artist credits during catalogue indexing. Download enrichment and catalogue scans use the shared rate-limited/cached MusicBrainz artist lookup. Unresolved or unavailable lookups preserve the original credit and flag it for follow-up. Added unit tests for combined artist preservation, verified split, unresolved credits and featured-artist verification. Go/frontend/DB migration tests and live MusicBrainz/runtime checks have not yet been run; download-progress UI now shows a separate review badge beside the per-track download state when the pre-download MusicBrainz check flags a credit; UI/runtime verification remains pending.

- **2026-12-15 — Make MusicBrainz track/disc completeness release-aware.** Metadata enrichment now requires a track number only when the matched release confirms multiple entries (including a multi-disc release), and a disc number only when multiple media are confirmed. Unknown release structure and confirmed single-track/single-disc releases do not trigger unnecessary re-enrichment. Added automated unit coverage. GitHub Actions run 49498165791 passed the frontend build, `go test ./...`, Docker image build, and ZimaOS Compose/MariaDB bootstrap checks. Direct live MusicBrainz lookup/runtime verification remains pending; API documentation confirms that release media expose per-medium `track-count` and a release-level media list.


- **2026-12-15 — Add MusicBrainz multi-disc JSON fixture tests and compact track metadata view.** Added fixture-based JSON decoding and merge tests for a recording on disc 2 of a two-disc release, per-medium track totals, the `number` fallback when `position` is absent, and unmatched recordings. Music Management track details now default to a compact summary with translated-title/album slots when available, main artist plus only distinct additional credits, duration and curation status; an expandable section reveals the other fields returned by the current detail API and automatically includes additional returned fields. Follow-up implementation now adds versioned catalogue fields and preserves the complete ffprobe metadata/tag payload; the expanded storage/API path is implemented but still requires migration and representative-file verification. Automated and runtime checks remain pending.

- **2026-12-15 — Fix track-search download and results UX.** Traced the cyclic-object-value error to React's click event being passed as the `confirmPotentialMatches` argument by the Download button's direct handler binding, then serialized into the request body. The button now passes an explicit boolean and the API helper strictly normalizes the flag. Removed the inert Find Tracks Back button. Added a clear-previous-results button beside the preserved-selections notice in both search modes; clearing result cards preserves selected tracks and their review/download panel. Frontend build and runtime verification remain pending.

- **2026-12-15 — Fix Music Management visibility after login.** Updated the successful-login flow to refresh the tenant-mode flag from the authenticated account's provisioning state. The previous flow only set this flag during initial page load, which could leave Music Management incorrectly disabled after logging in without a full reload. Automated frontend build and ZimaOS runtime confirmation remain outstanding.

- **2026-12-15 — Initial consolidated roadmap created.** Audited the integrated release branch and documented implemented functionality, automated checks, runtime testing still required, planned Music Management/playlist work, deployment follow-ups, MariaDB backup targets and project constraints.
- **2026-12-15 — Integrated ZimaOS test template aligned.** Replaced the obsolete multi-user-test image with the integrated-phase3-music-management image; changed the isolated test port to 7292; aligned the music bind mount with /media/Internal HDD-Storage/Navidrome/$AppID; set the default container timezone to Europe/Amsterdam; corrected runtime instructions for automatic per-user music folders and documented the actual AppData backup location. ZimaOS runtime validation remains outstanding.
- **2026-12-15 — Fix test music directory naming.** Replaced the Navidrome music bind mount's `$AppID` path with the explicit `/media/Internal HDD-Storage/Navidrome/explo-test` path. The generated ZimaOS identifier remains a platform-level app identifier only; it is no longer used for the music-library directory or, after the follow-up below, persistent AppData.
- **2026-12-15 — Request stable Explo-Test Compose/container naming.** Added the top-level Compose project name `explo-test`, explicit names for the Explo, MariaDB and one-shot secrets-init containers, and the ZimaOS display title `Explo-Test` to `docker-compose.multi-user.yaml` while preserving the existing CasaOS application ID. Updated the runtime guide to distinguish the requested Compose/container names from ZimaOS's independently generated AppID and to require verification because ZimaOS may override Compose naming. No runtime naming change is claimed until the next import is inspected.

- **2026-12-15 — Use an application-named AppData directory for Explo-Test.** Replaced every `/DATA/AppData/$AppID/...` bind-mount source in `docker-compose.multi-user.yaml` with `/DATA/AppData/explo-test/...` for secrets, bootstrap, MariaDB, config and data. This ensures the persistent folder is named after the application regardless of ZimaOS's generated `custom__...` AppID. Existing test data must be copied or migrated safely before reinstalling; do not delete the previous generated AppData directory until the new deployment is verified.


## Follow-up — Library integrity prioritisation, filtering and search-result isolation

**Status: implementation in progress on `feature/metadata-integrity-refinements`, based directly on integrated commit `6f29bb92c674691b5bc8dc5397f38b3dcb75ebad`.**

- [x] Fix Find Tracks' “Clear previous results” action so it removes only the result set for the search mode whose button was clicked (single-track or multi-track). Results from the other mode and independently selected/downloadable tracks are retained. The collapsed-state map is also reconciled against the remaining result cards.
- [ ] Add regression coverage for clearing single-track results while retaining multi-track results, and vice versa; verify selected tracks remain available for download.
- [ ] Add a distinct Library Integrity attention category for titles stored only in non-Latin scripts where a romanised form can be reliably generated. For example, detect `オトノケ` and suggest the display title `オトノケ - Otonoke`; do not flag titles that already contain their Latin/romanised form. Keep the original-script title intact and present the romanisation as a proposal, not an automatic metadata change.
- [ ] Add a regression test proving Japanese-only `オトノケ` is detected and an already romanised/mixed-script title is not incorrectly flagged. The exact generated romanisation must be verified before a suggestion is shown.
- [ ] Set and preserve the requested Library Integrity attention order: **1. track artwork; 2. album artwork; 3. romanisation-only titles; 4. other metadata-repair findings; 5. artist artwork; 6. duplicate detection.** Track and album artwork must remain separate priority categories; romanisation must sit below both artwork categories and above other metadata findings.
- [x] Add a compact, independent filter directly below the rightmost summary block (the Duplicate Groups block in the current five-block layout), aligned to the top-right of the summary area. It occupies the fifth column of a fixed five-column row beneath the summary blocks, matching the Duplicate Groups block width, with a compact 20px height. Its width and height do not expand or contract at narrower viewport widths; keep this deliberate fixed sizing unless the user asks to change it.
- [x] The Library Integrity filter matches title **or** artist **or** album; a match in any one field keeps the relevant track/result visible. It filters artwork findings, metadata findings and duplicate groups independently of the dedicated Find Tracks search, which remains unchanged.
- [ ] Verify the filter's placement and sizing at the current five-summary-block layout and at responsive widths / any expanded summary layout.
- [ ] Verify the new category ordering, suggestion safety, filtering and search-result isolation in the browser, then run frontend build, Go tests and the integrated Docker build before publishing an image.

**User-reported diagnostic context:** before the YouTube Music romanisation integrity fix was implemented, manually entering an alternative title in the Metadata & Cover options before downloading did not produce a correct result. The same title-convention corruption was observed for “Kekka Orai” by Kocchi no Kento, not only the Creepy Nuts tracks. This is important regression context: a manually supplied title did not bypass the faulty downstream title handling, so testing must verify the final downloaded tags and filename, not merely the search form or preview. Do not treat the current manual-edit display behaviour as proof that the original download/enrichment defect is fixed.

**2026-12-16 change log:** Started this follow-up from the complete integrated branch after the YouTube Music title-integrity fix. Scoped “Clear previous results” to the clicked search mode while preserving selections. Added the independent Library Integrity title/artist/album filter beneath the rightmost summary block; romanisation detection, distinct artwork categories, priority ordering and regression-test/build verification remain outstanding. No build, test suite, Docker build or image publication is claimed complete by this entry.

## Follow-up — Navidrome playlist reliability and Playlist Management

**Status: planned; implementation has not started.** This work follows the existing Music Management and multi-user catalogue implementation. Keep the existing top-level navigation and add a view switch inside Music Management, following the same interaction pattern as Find Tracks / Metadata Repair.

### Navidrome playlist reliability

- [ ] Reproduce and identify why playlists created through Explo are not reliably populated or used by Navidrome. Do not treat the initial code-path finding as a confirmed root cause until verified against a real Navidrome instance.
- [ ] Trace the complete flow from Explo playlist selection/cache through track availability, Subsonic song matching, playlist creation/update and Navidrome's returned playlist contents.
- [ ] Fix track matching so the playlist publisher uses reliable identifiers where available and robust title/artist matching only as a fallback. Avoid silently treating unmatched tracks as successful playlist entries.
- [ ] Make partial matches explicit and diagnosable: preserve the playlist, report which tracks were not found, and make retries safe without creating duplicate playlist entries.
- [ ] Verify playlist contents in Navidrome itself, including correct track IDs, ordering, duplicate handling and behaviour when a library track is unavailable.
- [ ] Distinguish Explo's saved/discovery playlist data from Navidrome's actual playlist records; do not assume that a cached Explo playlist has been published successfully.

### Music Management — Playlist Management view

- [ ] Add a Playlist Management view switch alongside the existing Music Management view, using the same clear toggle/tab pattern as Find Tracks and Metadata Repair.
- [ ] Provide a playlist overview with source, ownership, sync status and track count, keeping each tenant's playlists isolated.
- [ ] Support viewing playlist contents and creating, renaming and deleting playlists.
- [ ] Support adding/removing tracks and changing their order, with changes persisted in Explo and reflected in Navidrome.
- [ ] Implement reliable two-way synchronization with Navidrome: detect external playlist creation, rename, deletion and track/order changes, and propagate Explo-side changes without destructive overwrites.
- [ ] Handle divergence and conflicts non-destructively; preserve unavailable tracks and report them rather than silently dropping them.
- [ ] Ensure repeated syncs are idempotent and do not duplicate playlists or tracks. Match playlists safely rather than relying solely on a potentially ambiguous name.
- [ ] Add automated tests for playlist CRUD, ordering, duplicate prevention, unmatched tracks, retry behaviour, two-way changes, conflict handling and tenant isolation.
- [ ] Run integration tests against MariaDB and a real or representative Navidrome Subsonic API, then verify the resulting playlist contents in the Navidrome UI/API.

**Initial code-path finding (not yet a confirmed root cause):** the current Subsonic client resolves each candidate track through `search3`. Tracks that cannot be matched are left without a Navidrome song ID; playlist creation filters out empty IDs. This can produce a partial playlist when only some tracks match, or prevent creation when none match. The exact reason the user's existing playlists are not appearing/populating must still be reproduced and traced end-to-end before calling this the root cause.

**2026-12-16 change log:** Removed the Find Tracks page's standalone solid `#101010` background and redundant inner horizontal padding so it uses the same shared application background and content width as the other main pages. Smaller dark panels used for controls and metadata cards are intentionally retained. Playlist reliability, Playlist Management, custom backgrounds, and curated/non-curated album/artist consistency are recorded above as planned work; none of those roadmap features are claimed implemented.


## Follow-up — Personal backgrounds and curated/non-curated library consistency

**Status: planned; implementation has not started.**

### User-selectable application backgrounds

- [ ] Allow each user to set a custom application background by uploading a local image.
- [ ] Also allow a custom background to be configured from an image URL.
- [ ] Provide an explicit control to switch between the saved custom background and the default application background without deleting either choice.
- [ ] Provide a separate clear/remove action that deletes the saved custom background configuration and returns the user to the default background.
- [ ] Keep the custom background saved while the default background is active, so users can switch back to it later.
- [ ] Persist background preferences per user/tenant, enforce safe upload validation and size/type limits, and handle inaccessible or invalid URLs gracefully.
- [ ] Add tests for upload, URL configuration, persistence, switching to default and back to custom, clearing the custom background, and user isolation.

### Curated and non-curated library synchronization

- [ ] Ensure album changes made in the curated library are reflected in the corresponding non-curated library entries, and vice versa.
- [ ] Ensure artist changes made in the curated library are reflected in the corresponding non-curated library entries, and vice versa.
- [ ] Define and enforce reliable identity/linking for corresponding albums and artists across both library partitions; do not rely on display names alone where stable IDs are available.
- [ ] Synchronize applicable metadata and artwork changes bidirectionally without overwriting newer or intentionally distinct values.
- [ ] Handle entities that exist in only one partition, conflicting edits, merges and deletions safely and explicitly.
- [ ] Keep track-level curation state and partition membership intact while synchronizing shared album/artist information.
- [ ] Add regression and integration tests covering edits from both directions, artwork, metadata, conflicting changes, duplicate entities, missing counterparts and tenant isolation.
- [ ] Verify consistency after repeated syncs and after library rescans; synchronization must be idempotent and must not create duplicate albums or artists.

**2026-12-16 change log:** Added the requested custom-background controls and curated/non-curated album and artist consistency requirements to the roadmap. These are planned items, not implemented features.

## Music catalogue reliability and management UX corrections

**Status: shared discovery and scan-safety implementation complete; automated regression checks pass.** The remaining acceptance item is comparing the catalogue against the user's actual music root. These items were reported during live use of Music Management.

### Library scan completeness

- [ ] Reproduce the incomplete scan against the user's actual music root and identify which files/folders are being missed; report the number of discovered, indexed, skipped and failed files separately.
- [x] Expand the scanner's extension allowlist with additional ffprobe-supported audio formats (M4B, AMR, AC3/EAC3, CAF, TTA, TAK, DSF/DFF, RealAudio, Matroska audio, Speex and MPEG audio variants), while retaining case-insensitive extension matching. Tests cover collection of representative added extensions. Confirm actual format decoding in CI/runtime and compare against the user's library.
- [x] Remove generic directory pruning: the scanner now traverses hidden folders and nested folders named `cache`, `config` or `logs` beneath the configured tenant music root. Audio extension and ffprobe audio-stream validation determine whether files are indexable. Tests cover hidden and nested folders.
- [ ] Review symbolic-link handling. The current walker skips symlinks, so music reachable through a symlink is not indexed; define safe, cycle-resistant handling for links inside the configured music root.
- [x] Treat any per-file indexing failure as a failed scan, include the total failure count and up to five file-specific diagnostics in the scan error, and prevent missing-track/album reconciliation from running on that scan. The scan manager records the failed status and error; the new failure-summary helper has unit coverage. The UI still needs to present this status clearly.
- [x] Failed scans do not reconcile missing tracks/albums. An empty scan also refuses reconciliation when tracks are already indexed, protecting against an incorrect root or a library containing only unsupported extensions.
- [x] Add deterministic permission-denied traversal and mixed-success scan tests. Unit coverage includes symlink exclusion, unsupported extensions, case-insensitive extension matching, actual ffprobe audio-stream validation in both scanners, a real ffprobe decode of a generated PCM WAV fixture, direct catalogue/Metadata Repair discovery parity across nested/hidden/cache/config folders, and a MariaDB-backed test proving failed mixed scans do not reconcile old tracks.
- [x] Keep catalogue discovery aligned with the Metadata Repair integrity scanner's supported audio extensions and traversal. Both scanners use the shared `src/audioformats` registry and `WalkAudioFiles` implementation, including canonical-root validation, hidden/nested folders, symlink exclusion and identical extension matching. Both require an actual audio stream, so video-only MP4 files are excluded. CI run 50018237970 passed the Go suite, real ffprobe WAV test, permission-denied test, MariaDB mixed-scan test, frontend build, Docker build, ZimaOS Compose bootstrap and Go lint.
- [ ] Verify scan results against a real library by comparing discovered audio files with indexed tracks, including both curated and non-curated folders.

**Initial code review findings:** the scanner currently uses a fixed extension allowlist (`.mp3`, `.flac`, `.opus`, `.ogg`, `.oga`, `.m4a`, `.aac`, `.wav`, `.ape`, `.wv`, `.mpc`, `.wma`, `.aiff`); skips symlinks; and prunes hidden directories plus directories named `cache`, `config` or `logs` at any depth. This gives concrete candidates for missed files, but the exact cause for the user's library must be confirmed against the actual files and paths.

### Music Management view-aware live filter

- [x] The existing catalogue API remains view-specific; the Music Management input now filters the currently selected Tracks, Albums or Artists view only.
- [x] Keep the curated / non-curated / all scope as an explicit independent filter; make the interaction between scope and the selected entity view predictable.
- [x] Apply a 250 ms debounced filter while typing; Enter also applies the current value immediately. The separate Search button has been removed.
- [x] Filter changes reset pagination, and clearing the input reloads the unfiltered selected view.
- [x] Clear previous rows immediately when the effective query changes; the existing empty state is shown while loading and when no matches are returned.
- [x] Added request sequencing so stale catalogue responses are ignored; failed requests clear the displayed rows rather than leaving results from a prior query.
- [ ] Add automated frontend/API tests for each view and scope, rapid typing, reverting a pending filter, clearing, zero matches, pagination reset and out-of-order responses. The frontend package currently has a production build script but no dedicated test script.

### Track filename editing

- [ ] Add an editable filename field/action to the track metadata editor, separate from the audio tag/title fields.
- [ ] Allow the user to correct the filename independently of the track title and preserve the existing file extension unless the format is intentionally changed through a supported conversion workflow.
- [ ] Perform a safe filesystem rename within the tenant's configured music root only; reject path traversal, invalid names and collisions, and never allow moving a file outside the tenant library.
- [ ] Update the catalogue relative path, path hash and file metadata atomically with the filesystem operation, with rollback/recovery handling if the database update fails.
- [ ] Ensure filename changes preserve curated/non-curated partition membership and do not break Navidrome visibility or playlist references.
- [ ] Add tests for normal renames, Unicode names, punctuation, extension preservation, duplicate filenames, invalid paths, permission errors, rollback and tenant isolation.
- [ ] Verify that a corrected filename remains correct after a subsequent library scan and that the audio tags remain independently editable.

### File browser clearing/reset

- [ ] Keep the existing planned clear-selection action, which deselects the selected folder or track without leaving the browser.
- [ ] Add a distinct clear/reset-browser action that clears the current browser selection and transient browsing/filter state and returns the browser to its initial root state without deleting or modifying any music files.
- [ ] Make the distinction between clearing a selection and resetting the browser view explicit in the UI.
- [ ] Test reset from nested folders, with selected tracks/folders, with active filters and after navigating away and returning.

**2026-12-17 change log:** Recorded the reported incomplete Music Management scan, view-aware live filtering requirements, independent filename editing, and a full non-destructive file-browser reset. The roadmap already contained a planned clear-selection action for the Metadata Repair folder browser; the new reset action is separate and does not delete files.

**2026-12-17 implementation update:** Added the first scanner safety correction on `fix/music-catalogue-and-filter-ux`: any file that is discovered but cannot be indexed now causes the scan to finish as `failed` with a failure count and up to five path-specific diagnostics. Missing-track and missing-album reconciliation is skipped entirely for that scan. Added unit tests for the failure summary. This does not yet resolve which formats/folders are being missed, and no full test/CI result or real-library verification is claimed yet.


**2026-12-17 implementation update (continued):** Expanded scanner discovery to additional audio extensions and stopped pruning hidden/nested `cache`, `config` and `logs` directories inside the configured music root. `ffprobe` results must contain an audio stream. Empty scans refuse to mark existing tracks missing. Added scanner tests for hidden/nested folders, new extensions, case-insensitive matching, video-only probe rejection and failure summaries. Music Management now applies a 250 ms view-specific live filter, clears stale rows while a new query is pending, resets pagination, ignores out-of-order responses and shows an explicit Clear control. Dedicated frontend interaction tests are still outstanding. CI run 50013101433 passed Go tests, frontend production build, Docker build and ZimaOS Compose/MariaDB bootstrap for commit `2f508ced`; the follow-up that applies a pending filter immediately when switching view/scope is commit `30658fe0` and its CI run is still in progress.


**2026-12-17 follow-up — Compare catalogue discovery with Metadata Repair and add a second artwork provider.** The Metadata Repair Library Integrity scanner independently traverses the tenant music root and uses a separate audio-extension allowlist. Its allowlist includes `.mp4` and `.aif`, which were missing from the Music Management catalogue scanner; the catalogue scanner now recognises both, while retaining ffprobe audio-stream validation to reject video-only MP4 files. The first scanner work package now also includes alignment tests between both discovery paths and a separate YouTube Music artwork lookup button beside MusicBrainz in track artwork repair. YouTube Music suggestions must remain review-first and use the existing rollback-safe artwork proposal pipeline. These additions have not yet been runtime-verified.

**2026-12-17 implementation update — YouTube Music artwork lookup:** Added a dedicated authenticated YouTube Music artwork suggestion endpoint and a separate button beside MusicBrainz in track artwork findings. The lookup searches by existing title and artist (using album as an additional ranking signal), requires both title and artist to match, validates the provider image host, and displays a separate preview. Selecting it creates an existing rollback-safe artwork proposal; it does not overwrite artwork automatically. This uses the account's private `config/browser.json` authentication and the bundled YouTube Music search script. Added unit coverage for match scoring. CI and runtime testing are pending.

**2026-12-17 scanner hardening update:** Centralised the supported audio-extension registry in `src/audioformats` and switched both Music Management catalogue discovery and Metadata Repair integrity scanning to the same helper. This removes their separate extension lists as a source of drift and expands integrity scanning to the catalogue's supported formats. Both scanners now reject extension-matching files whose ffprobe output contains no audio stream. Added tests for extension matching (including uppercase extensions), symlink exclusion, traversal-root errors, actual ffprobe command output and video-only rejection. The catalogue's configured root remains authoritative and generic nested-folder pruning remains disabled. The two scanners intentionally retain different traversal-error policies: catalogue indexing fails the scan before missing-track reconciliation, while the integrity report records per-file/path scan errors and continues so findings remain visible. A real-library scan comparison and permission-denied/mixed-failure tests are still outstanding.

**2026-12-17 YouTube Music artwork configuration correction:** The artwork lookup now receives the exact `YTMUSIC_AUTH_FILE` configured for the discovery provider (default `/opt/explo/config/browser.json`) rather than incorrectly assuming that it lives inside the tenant data directory or ignoring a custom auth path. Added service-level tests for missing authentication configuration and successful invocation of the bundled search command with an empty result set. CI is pending for these follow-up commits.

**2026-12-17 follow-up — Shared traversal implementation:** Expanded `src/audioformats` from a shared extension registry into the common `WalkAudioFiles` implementation. Both the catalogue scanner and Metadata Repair integrity scanner now use identical recursive traversal, hidden-folder handling, symlink exclusion, regular-file checks and extension matching. The integrity scanner retains partial-report semantics by recording per-path traversal/probe errors and continuing; the catalogue scanner fails before indexing/reconciliation if traversal was incomplete. Added an explicit integrity test proving video-only MP4 files are not treated as audio. The first run exposed a test assertion wording mismatch (the scanner emitted the correct `ffprobe did not find an audio stream` diagnostic); the assertion was corrected. Fresh CI for the latest shared-walker/test changes is pending.

**2026-12-17 scanner parity test:** Added an end-to-end unit test that creates representative audio files in nested, hidden, `cache` and `config` directories and compares the catalogue scanner's discovered-file count against the Metadata Repair integrity scanner's actual scanned-file count using the same ffprobe fixture. This directly guards against the original class of missing-file discrepancy. CI for the new parity test is pending.

**2026-12-17 authentication consistency fix:** Passed the configured discovery `YtMusic.AuthFile` value into the web server and use that same path for artwork lookup. This keeps artwork search aligned with the actual YouTube Music discovery authentication setting, including custom `YTMUSIC_AUTH_FILE` values. CI is pending.

**2026-12-17 real decoder coverage:** Added a test that generates a valid PCM WAV file and runs the actual `ffprobe` binary against it, verifying that the scanner accepts a real audio stream and receives a duration. The Go test workflow now installs ffmpeg/ffprobe, and the Docker builder stage installs ffmpeg so the same test runs during image builds. Permission-denied and mixed-success database reconciliation tests, plus comparison against the user's actual music root, remain outstanding. Latest CI is pending.

**2026-12-17 root and failure-path hardening:** The shared walker now validates that the configured root exists, is a directory and is canonical (not a symlink), matching the integrity scanner's prior root checks and closing a catalogue-only gap. Added permission-denied traversal tests (the catalogue must fail while the shared walker reports the path and continues for integrity reporting) and a MariaDB-backed mixed-success scan test proving that a valid file can be indexed while a bad candidate fails the scan without marking older tracks missing. These new regression tests are in CI now.

**2026-12-17 mixed-scan integration test passed:** GitHub Actions run `50017578721` passed the full Go suite, frontend production build, Docker build (including the real ffprobe WAV test) and ZimaOS Compose/MariaDB bootstrap. The MariaDB-backed catalogue integration test now confirms that a mixed scan can index a valid WAV, fails on an invalid MP3, reports the failing path and does not mark previously indexed tracks missing. Additional permission-denied and canonical-root regression tests were added afterward and are awaiting their own CI result.

**2026-12-17 scanner implementation validation:** CI run `50018237970` completed successfully for commit `d204398b766103a5ce02c07f31afade1aead208b`. It passed the full Go suite (including the MariaDB-backed mixed-success/no-reconciliation test and permission-denied traversal test), frontend production build, Docker image build with real ffprobe coverage, ZimaOS Compose/MariaDB bootstrap, and the newly added golangci-lint job. The only scanner acceptance check still requiring the user environment is comparing the discovered catalogue entries against the actual music root and confirming the previously missing songs appear.

**2026-12-17 first work package completion:** The first three Phase 3 packages (shared scanner reliability, safe reconciliation and view-aware live filtering) are implemented. The requested YouTube Music artwork lookup was added alongside the existing MusicBrainz button within this package. CI run `50018237970` passed Go tests, actual ffprobe WAV probing, MariaDB mixed-scan/no-reconciliation coverage, frontend build, Docker build, ZimaOS Compose/MariaDB bootstrap and Go lint. The remaining user-side acceptance checks are (1) compare catalogue discovery against the real music root and confirm the previously missing songs are present, and (2) perform a live YouTube Music artwork search and review/apply/restore a suggestion. PR #17 remains open and no image has been published from this branch yet.

**2026-12-18 Han-only romanisation regression fix:** Updated the YouTube Music romanisation helper to use complete Janome dictionary readings for Han-only titles before falling back to Chinese pinyin. This avoids letting a short, unreliable `langdetect` classification suppress a valid Japanese reading, while still refusing Han-only text that lacks complete Japanese dictionary evidence. Language detection now uses a fixed seed for reproducibility. Added a regression test that deliberately simulates a Chinese language misclassification for `最低界隈`. Code is committed on `feature/safe-title-romanisation`; CI validation is pending.


**2026-12-19 — Manual search-download metadata contract regression:** Traced two reported symptoms to the same frontend API payload allowlist. `prepareTrackForDownload()` correctly prepared romanised title/artist values and approval booleans, but `downloadSearchedTracks()` omitted `titleRomanized`, `artistRomanized`, `titleSuffixApproved` and `artistSuffixApproved`. The backend therefore rejected a valid selected alternative as unapproved, and the romanisation tag values were lost before the queued download. The payload now preserves all four fields, and the private queued-track JSON also retains the romanisation fields so they can reach the metadata writer. Added a backend regression test for JSON decoding, romanisation retention and approval validation. CI is required before merge/publication.


**2026-12-19 — Expanded metadata management and artist-folder/file organisation requirements (planned):**

- Metadata Repair must become expandable in the same way as the expandable song-information view. The compact view should remain easy to scan, while expanding a track exposes a broader, clearly grouped set of editable metadata fields and identifies which fields are missing, inconsistent or potentially incorrect. The editable coverage should extend beyond the current title/artist/album basics to the other useful tags supported by the audio formats and metadata writer (for example: alternate, translated and romanised titles; artist credits and additional artists; album artist; composer and contributors; genre; date/year; track and disc numbers; MusicBrainz IDs; and other supported identifiers). The UI must only offer fields that can actually be read and written for the file format; unsupported fields must not be presented as if they were saved.
- Metadata Management must coordinate tag edits with the on-disk library layout. Changing a track's artist tag must place the file in the corresponding artist folder, creating the folder when necessary and preserving the existing album/disc hierarchy and filename where safe. The same safe relocation rules used for album-folder changes should apply: canonical paths, sanitised path components, collision detection, no overwriting, and a recoverable/rollback-safe operation.
- When an artist name is changed for one track, scan for other tracks credited to the previous artist name and ask the user whether the change should apply to those tracks too. Show the affected tracks and make the scope explicit before applying a bulk change; changing one track must never silently rename or move the rest of the artist's library.
- If the user confirms the bulk artist change, update the relevant artist metadata consistently and move all selected tracks into the new artist folder, preserving their album and disc subfolders. The operation must work across both curated and non-curated trees while preserving each track's existing curation status and corresponding path partition. It must not move a track from one curation status to the other as a side effect of an artist rename.
- The single-track and bulk workflows must handle existing destination folders, duplicate filenames, artist-credit variations and multi-artist credits safely. Present a review of planned tag and file moves, report per-track outcomes, and support rollback/recovery rather than leaving tags and paths out of sync.

**Status:** Requirements recorded; implementation and acceptance tests are still outstanding. Do not treat this as implemented merely because the existing album relocation work is available.


**2026-12-19 — MusicBrainz-first artist-credit segmentation correction:** Fixed the YouTube Music artist-credit verifier so it no longer accepts a provider's premature punctuation split without testing adjacent name groupings. It now reconstructs candidate artist names using the original join phrases, verifies candidate groupings against MusicBrainz, and chooses the valid segmentation with the fewest artists. This preserves verified names containing punctuation (including `MYTH & ROID`) while allowing credits such as `Aiobahn +81 & DEMONDICE` to resolve as `Aiobahn +81` and `DEMONDICE` when those exact names are verified. If no complete verified segmentation exists, the original joined credit is retained and flagged for review rather than fabricating artist identities. Added regression tests for grouped names and full-credit priority. CI and runtime validation are pending; no release image has been published for this change.

**2026-12-19 — Library Integrity filepath ↔ metadata conflict detection and correction (high priority / planned):**

- Extend the Library Integrity scan to compare the actual relative filepath and directory hierarchy with the track's embedded metadata and the corresponding catalogue values. At minimum, check artist, album and track-title components, while accounting for the library's established artist/album/disc layout, sanitisation rules, multi-artist credits and curated/non-curated partition.
- Report each conflict with the file path, the relevant metadata values, the expected canonical path and a clear reason for the mismatch. Distinguish a path that is inconsistent with otherwise coherent metadata from metadata that is itself incomplete or conflicting; do not silently assume that either side is correct.
- Offer a review-first action to move the file to the path suggested by the verified metadata, without changing its tags. Also allow the user to manually edit the relevant metadata fields in the finding, review the resulting destination path, and then apply the metadata change and move together.
- Create missing artist, album and disc destination folders as part of the approved operation. Reuse existing folders case-insensitively where appropriate; preserve the filename and extension by default, preserve disc subfolders where they remain valid, and keep the file within the authenticated tenant's music root and its existing curated/non-curated partition.
- Make the filesystem move, audio-tag write and catalogue path/metadata update one recoverable operation. Validate canonical paths and sanitised components, reject traversal and symlinks, detect destination collisions before applying, never overwrite another file, and provide rollback/recovery if any step fails.
- Show a preview of the old path, proposed path and metadata changes, require explicit confirmation, and report per-file outcomes. A scan alone must never move files or rewrite metadata.
- Add automated coverage for filepath/metadata mismatch detection, false-positive avoidance, manual metadata entry, destination-folder creation, reuse of existing folders, collision and rollback handling, multi-artist credits, disc hierarchy, curated/non-curated partition preservation, subsequent scan consistency and tenant isolation. Follow with runtime acceptance against a representative ZimaOS/Navidrome library.

**Status:** Requirements recorded as a high-priority Phase 3 work package. Detection, review UI, manual correction and safe relocation are not yet implemented as a complete workflow; do not treat existing album-folder relocation or metadata editing as satisfying this requirement.

**2026-12-19 — In-app music player (planned / deferred):**

- Add a proper in-app player for tracks already downloaded into the authenticated user's Explo music library. Playback must use tenant-authorized streaming and must not expose another user's files.
- Provide a persistent player experience while navigating Explo, including play/pause, seek/progress, volume, track information and artwork, plus queue controls and the ability to play a track, album or selected tracks.
- Support browser playback and seeking through an authenticated streaming endpoint with HTTP range requests; report unsupported media formats clearly.
- The player must be fully dismissible: closing it removes the player UI completely, rather than merely collapsing it into a mini-player. It stays closed until the user explicitly starts playback or opens it again. Closing the player must not delete, alter or otherwise affect downloaded tracks.
- Add automated coverage for tenant isolation, stream authorization, range/seek behavior, queue/player state and close/reopen behavior, followed by browser and ZimaOS runtime acceptance testing.

**Status:** Scope recorded for later implementation. Deliberately deferred; no player code has been started.



**2026-12-19 — Daily Jams curated-library duplicate investigation and first hardening change:** The automatic Daily Jams path uses the same Navidrome search3 presence check as other acquisition runs; there is no separate curated-library exclusion. A track is only marked present when a search result passes both tenant filepath validation and BestMatch. The Subsonic request previously omitted songCount, leaving the server's default 20-song result window. For common/ambiguous titles, the matching curated file could therefore be omitted from the candidates before scoring, causing a false “not present” result. Expanded the search window to 500 songs and explicitly disabled unused album/artist result groups. Added request-parameter regression coverage and tenant-path tests for both curated and non-curated files, including rejection of another tenant's curated path.

**Investigation caveat:** This fixes a concrete candidate-truncation weakness, but the exact historical duplicate reports cannot be attributed conclusively without their Navidrome search responses/logs. Continue validating title/artist scoring, MusicBrainz fallback semantics and real ZimaOS/Navidrome paths before calling the Daily Jams duplicate issue fully resolved.


**2026-12-19 — Actionable romanisation integrity findings (implementation in review):**

- Give each missing-TITLEROMANIZED finding a MusicBrainz-backed romanisation lookup and a manual title input. The lookup must return only the romanised-title candidate; it must not create or expose a broad multi-field metadata proposal.
- Let the user review/edit the candidate and create a preview that changes only `title_romanized` (written as `TITLEROMANIZED` for MP3 and the format-specific equivalent for other supported audio containers). Show current and proposed values before applying.
- Reuse the existing verified-backup apply/accept/restore lifecycle. Applying requires an explicit user action; the original remains recoverable until acceptance. A scan alone never changes tags.
- Keep the finding actionable even when no provider suggestion exists by allowing manual romanisation entry. Report provider lookup failures and empty results clearly.
- Regression coverage must prove the suggestion endpoint returns no unrelated fields, the preview contains only `title_romanized`, and the existing backup/restore lifecycle remains intact across supported formats.

**Status:** UI and endpoint implementation underway; CI and runtime verification pending.


## Track curation controls and reverse curation

**Status: Partial implementation — automated validation pending; runtime testing required.**

- The Tracks list now has a compact outlined **Curate** action for non-curated tracks. The first click arms the action and changes it to a green **Confirm** button; the second click invokes the existing tenant-scoped curation endpoint.
- Track details now expose **Remove curation** for curated tracks. This calls a new authenticated tenant-scoped reverse operation that copies the audio into the corresponding non-curated path, creates missing directories, copies recognised artist/album artwork sidecars without overwriting existing files, updates the track path/hash/curation state, and reuses or creates the matching non-curated album catalogue entry.
- Both operations are blocked while a catalogue scan is running and reject missing, unsafe, or colliding source/destination paths.
- Curation source-folder cleanup now removes only an empty directory rather than recursively deleting it, protecting unindexed files and artwork.
- Remaining work before release: add integration tests for both directions (including album split/reuse, sidecar conflicts, missing source, destination collision, and rollback); review failure recovery when filesystem and database commits disagree; implement the separately specified Folder Structure Repair scan/preview/apply workflow; then run the full CI suite and test on ZimaOS/Navidrome.
- The current implementation is not yet a full implementation of the broader Folder Structure Repair specification. In particular, artist-folder mirroring, configurable exclusions, 1425×1425 artwork conflict previews/selection, album-wide cross-partition selection, multi-primary-artist folder ownership and the user-confirmed repair-plan popup remain planned.

### Change log — 2026-12-19

- Added two-step Curate confirmation to the Tracks list and a Remove curation action in track details.
- Added the reverse curation backend endpoint and API client.
- Changed curation cleanup to avoid recursive deletion of source folders.


## Artist credit repair and MusicBrainz verification reliability

**Status: Initial implementation added to PR #31; full validation pending.**

- MusicBrainz artist lookups are now serialized with a one-request-per-second interval so concurrent artist-credit checks do not burst the service.
- If any artist lookup fails (including HTTP 503), the discovery pipeline preserves the complete original artist credit and marks verification as temporarily unavailable. A provider outage is not treated as proof that an artist or segmentation is invalid.
- Added regression coverage for preserving the complete `Aiobahn +81 & DEMONDICE` source credit when MusicBrainz returns HTTP 503.
- Added an Artist credit issues section to Metadata Repair. It can inspect supported artist-related tags on a selected track, expose primary artist, album artist, sort credit, composer, performer, conductor, lyricist, arranger, remixer, producer, engineer, writer, orchestra, ensemble, soloist and MusicBrainz artist IDs, and prepare a backup-backed metadata proposal for manual additions, removals or edits.
- Added a read-only tenant-scoped artist-credit inspection endpoint. Manual changes continue through the existing metadata proposal/apply/accept/restore lifecycle.
- Added a dedicated read-only MusicBrainz research endpoint that evaluates primary artist and album-artist credits independently, returns candidate artist groupings and verification/review reasons, and never applies results automatically. The UI places returned alternatives into editable fields for review.
- Remaining work: make research enumerate and rank alternative artist-credit segmentations independently of unrelated metadata enrichment; expose MusicBrainz artist IDs and match evidence for each candidate; provide multi-credit add/remove controls rather than only text editing; automatically surface flagged artist-credit findings from scans; test role-specific tags across supported audio formats.

## Folder Structure Repair — implementation requirements (planned)

- Build a dedicated Metadata Repair workflow with read-only scan, complete proposed-change preview, per-operation selection, explicit confirmation, apply and post-repair rescan.
- Enforce one-way artist-folder mirroring: curated-only artists require a matching non-curated folder and artist artwork copy; non-curated-only artists are valid and do not require curated counterparts.
- Detect and repair album-folder mismatches, missing album folders, misplaced tracks and obsolete empty folders. Never remove a folder containing an audio track.
- Respect all configured exclusions during both scan and repair. Excluded folders are not flagged, recreated or removed.
- Resolve artwork conflicts with side-by-side previews and image dimensions formatted as `1425×1425 pixels`; let the user keep either image or ignore the conflict for the current repair only. Ignored conflicts remain visible on future scans.
- For album metadata changes, find matching tracks across curated and non-curated partitions and ask which additional tracks should receive the same album metadata/folder change.
- For multiple primary artists, default folder ownership to the first listed primary artist. Allow selection of another credited primary artist and reorder the metadata so that artist is first without removing any other primary credit.
- Maintain strict tenant-root isolation, reject traversal/symlink escapes and collisions, preserve filenames/disc structure/curation state, and support recovery from multi-step failures.
- Status: implementation contract defined; engine not yet implemented.

### Implementation contract for the repair engine

1. Build a tenant-scoped inventory from both `curated/` and `non-curated/` roots in one read-only pass. Each inventory item must retain its partition, relative path, file identity, embedded artist/album/disc metadata, and filesystem identity (including symlink status).
2. Load the same configured exclusion rules used by the normal library scanner and apply them before any mismatch analysis. Excluded subtrees must not generate proposals or be used as evidence for folder cleanup.
3. Produce a deterministic repair plan with stable operation IDs. Include source/destination paths, reason, partition, affected tracks, and dependent artwork/folder operations. The preview must represent every proposed filesystem and metadata change, not a sampled subset.
4. Validate the entire selected plan again immediately before apply: source file identity/hash, destination absence, tenant-root confinement, no symlink traversal, no duplicate destinations, and no operation dependency conflicts. A stale plan must be rejected and rescanned.
5. Apply only explicitly selected operations. Stage file moves/copies and metadata updates with a journal; on any failure, roll back completed steps in reverse order and retain a recovery record if rollback itself fails. Never recursively delete folders; remove only directories proven empty after successful moves.
6. Re-scan both partitions after apply and report applied, skipped, conflicted, and failed operations separately. A successful response must not be emitted until the post-repair scan completes.

The scan and preview endpoints must be read-only. The apply endpoint must accept only plan IDs plus an explicit selected-operation ID set; it must never accept arbitrary source or destination paths from the browser. Artwork conflict choices are scoped to the current plan and must not silently become permanent exclusions.

### Alternative artist-credit enumeration contract

- Enumerate every MusicBrainz-verified contiguous grouping of the source credit, not only the minimum-artist segmentation currently selected by the resolver.
- Return each candidate as a separate editable credit set, preserving original join phrases, candidate artist names, MusicBrainz artist IDs, sort names, and per-artist match evidence.
- Rank exact whole-credit matches first, then complete multi-artist segmentations, while retaining all valid alternatives for review. Do not rank an unverified guess as a valid candidate.
- Research primary artist and album artist independently. A MusicBrainz outage or rate-limit response must preserve the untouched source credit and mark research incomplete rather than return partial alternatives.
- Candidate enumeration is read-only. Only a user-selected candidate may be converted into a backup-backed metadata proposal; no candidate is auto-applied.


## PR #31 — Folder Structure Repair and full artist-credit enumeration (in progress, 2026-12-19)

The following work is being developed on `feat/music-management-curation-controls-and-reversal`. It is not yet complete and is not approved for merge.

### Full alternative artist-credit enumeration — partial implementation

- Added a separate read-only MusicBrainz enumeration path that checks the complete joined credit first, then enumerates all verified contiguous segmentations.
- Candidate data retains exact source join phrases, MusicBrainz artist IDs, sort names, roles, and verification evidence. Exact whole-credit matches rank first; all other complete verified groupings remain available.
- Primary artist and album-artist credits are researched independently. Provider failures return an incomplete result with no partial candidate list.
- Added a Music Management review panel with editable credit fields and the existing backup-backed preview/apply/accept/restore flow. Accepting a changed credit starts a catalogue rescan so artist relationships can be rebuilt from the accepted tags.
- Added deterministic tests for alternative enumeration, exact-match ranking, join-phrase preservation, and discarding partial results after provider errors.
- **Still required:** run the complete CI suite against the latest branch head; exercise real MusicBrainz responses/rate limits; verify accepted credits and catalogue relationships across supported audio formats; check the UI interaction and failure paths.

### Folder Structure Repair — partial implementation

- Added a tenant-scoped, persisted, deterministic scan plan and an apply endpoint that accepts only a plan ID and selected operation IDs. Browser-supplied filesystem paths are not accepted by the apply operation.
- Current safe operations include creating a missing non-curated artist mirror for a curated artist, copying missing recognized artist artwork without overwriting existing files, and removing only revalidated empty album-level directories.
- Different artist artwork files are reported as conflicts with side-by-side previews. Ignoring a conflict is local to the current review; a later scan reports it again.
- Apply revalidates the tenant-root path, source identity/hash, destination state, and emptiness before modifying anything. Artist artwork installation is staged and uses a no-overwrite atomic link. Empty-folder removal uses a single-directory remove, never recursive deletion.
- Added unit tests for artist mirror creation, non-curated-only artists, artwork copying and overwrite protection, artwork conflicts, empty-folder cleanup, and stale-plan rejection.
- **Still required:** complete album-folder mismatch and misplaced-track detection/correction; artwork conflict resolution (choose either image with backup/rollback); ensure configured exclusions are honoured; add crash-recovery journaling for multi-operation apply; finish album metadata propagation across curated and non-curated tracks; expand symlink/race/recovery integration coverage; validate against representative libraries and Navidrome.

### Merge gate

PR #31 remains open. Do not merge or publish an image until both work packages are complete, latest Go lint/tests/frontend build/Docker build/ZimaOS Compose validation pass, and the remaining recovery and UI behaviours have automated coverage. Runtime acceptance against the user's ZimaOS/Navidrome library remains a separate required step.


### PR #31 continuation — folder repair implementation update (2026-12-19)

Additional work completed on the branch after the earlier PR #31 progress note:

- Folder Structure Repair now reads each tenant's `FOLDER_REPAIR_EXCLUSIONS` personal setting. The setting is editable in Settings, validated as comma-separated paths relative to the tenant music root, and applied to track moves, empty album-folder cleanup, artist mirror operations and artwork conflicts. Apply rechecks exclusions, so a plan created before an exclusion change cannot bypass the new setting.
- Misplaced-track candidates are now derived from the catalogue's indexed album title versus the current containing album folder, rather than comparing the track path with the album row's current path (which would be tautological). The proposed destination keeps the artist folder, partition, original filename and a detected Disc/CD subfolder.
- Explicit artwork conflict choices are available in both directions. Each replacement checks the source and destination hashes, stores the old destination under the tenant data root, then atomically replaces the image. The UI offers one direction at a time and keeps the backup for recovery.
- Added a durable per-tenant apply journal. It records each selected operation before mutation; the next scan or apply replays rollback for any unfinished operation. Recovery handles interrupted track moves, artwork replacements, artwork copies, artist mirrors and empty-folder removal. If recovery cannot safely complete, further repair work is blocked with an actionable recovery error rather than proceeding over uncertain filesystem state.
- Added tests for misplaced-track moves, stale source rejection, selected artwork replacement and retained backup, tenant exclusion behaviour, interrupted move recovery, and interrupted artwork replacement recovery.

**Still outstanding:** album-level metadata propagation across curated/non-curated matching tracks (including an explicit per-track review/selection step); further hardening and integration tests for concurrent filesystem changes, interrupted directory creation/removal and journal corruption; broader folder mismatch cases such as artist-folder naming, missing album directories and duplicate/collision handling; validate all UI workflows and run CI on the latest branch head. The existing journal is intentionally rollback-oriented: it restores unfinished operations rather than guessing whether a partially completed apply should be committed after a crash.

**Validation note:** recent CI runs exposed and prompted fixes for an unused test variable, obsolete rollback tracking, and missing references. Do not treat earlier CI results as validation of the latest commits. The newest workflow must pass lint, all Go tests, Docker build and ZimaOS Compose validation before merge.


### PR #31 continuation — album metadata propagation (partial implementation, 2026-12-19)

- Added a tenant-scoped catalogue endpoint that finds matching album tracks across curated and non-curated partitions. Matching uses the MusicBrainz release ID where available, with normalized album title plus album-artist credit as the fallback; the current album is always included.
- Added an album detail editor for album title, album artist and release year. Tracks in the current album are selected by default; matching tracks in the other partition are listed separately and require explicit selection.
- Preview creates an individual metadata proposal for each selected track through the existing backup-backed metadata repair flow. Apply is sequential; if a later track fails, earlier changes are restored where possible. The UI supports accepting the full applied set or restoring applied tracks, and starts a catalogue scan after acceptance.
- Added a MariaDB integration test for finding matching tracks in both curation partitions.

**Still required:** run the new integration test on CI; improve the partial-apply recovery presentation and add tests for one track failing during apply/restore/accept; confirm matching rules against real-world releases with differing album-artist credits; verify album title/artist/year propagation across supported audio formats and Navidrome grouping. Album artwork is deliberately not part of this metadata batch; it continues through the separate artwork proposal workflow.


### PR #31 continuation — recovery and validation hardening (2026-12-19)

- Folder repair now rejects symlink traversal in every resolved music/data path and rejects symlinked curated/non-curated partition roots. Scan and apply operations are serialized per tenant music root.
- Added a multi-operation failure test proving that when a later selected operation is stale, earlier file-copy operations are rolled back and pre-existing destinations remain untouched.
- The rollback journal records each operation only after its common source/destination/exclusion preconditions pass and immediately before mutation. Recovery is rollback-oriented and blocks subsequent scans/applies if it cannot safely restore the filesystem.
- Validation at commit `7afa60226f9200e147c5cc71dfb13fe6c400cb5f`: Go lint, Go tests, Docker build and ZimaOS Compose validation all passed. This includes the album metadata target integration test, exclusion validation, symlink rejection and interrupted move/artwork recovery tests.
- Validation at commit `cf26279eff5ddab9e1452eccf5463eb10347f365`: Go lint, Go tests (including the new multi-operation rollback test), Docker build and ZimaOS Compose validation all passed. Subsequent journal/directory fsync hardening is awaiting its own CI result. No release image was published.


### PR #31 continuation — artist-folder repair and collision/recovery coverage (2026-12-20)

- Folder repair inventory now includes each track's indexed main-artist name as well as its album title. A misplaced track can be proposed for relocation when either folder disagrees with catalogue metadata.
- Destination paths stay within the original curated/non-curated partition and preserve the original filename and recognized Disc/CD subfolder. Artist and album names are validated as individual path components.
- Existing expected destinations are reported as explicit path conflicts in the scan result. No file is overwritten; conflicts participate in deterministic plan identity and are sorted for stable review.
- Added regression coverage for simultaneous artist+album folder mismatch with Disc 2 preservation, destination collision preservation, corrupt recovery journals blocking scan, and idempotent journal recovery.
- Automated validation is pending. Actual ZimaOS/Navidrome runtime verification remains a manual gate; no merge or release image is authorized by this note.


### PR #31 continuation — album metadata apply-state reconciliation (2026-12-20)

- Album metadata propagation now reads the server-side proposal state after an apply request fails, because a lost HTTP response does not prove that the file operation failed.
- Any proposal confirmed as applied is included in rollback; proposals whose state cannot be fetched are marked unknown and surfaced as recovery issues rather than being silently treated as pending.
- Added a dedicated GET proposal API helper for this reconciliation path. The accept control remains available only when every proposal is confirmed applied.
- CI is running for the folder-repair and frontend changes. Failure-injection tests for restore/accept and live ZimaOS/Navidrome validation remain outstanding.


### PR #31 continuation — folder repair CI fixes and metadata acceptance recovery (2026-12-20)

- Fixed the folder-repair inventory handler to scan all three selected columns (relative path, album title and indexed main-artist name). The previous handler declared only two scan destinations and referenced an undefined artist variable; this was the compile failure in CI run #1433.
- Folder mismatch planning now compares both indexed artist and album names, targets the correct artist/album hierarchy inside the existing curated/non-curated partition, and preserves the filename and recognized Disc/CD subfolder.
- A pre-existing destination is surfaced as a path conflict and never overwritten. Mirror creation is suppressed for an artist with unresolved path conflicts or tracks already scheduled to move, avoiding misleading side operations while the artist's folder inventory is in transition.
- The Music Management folder-repair panel now displays each path collision with its source, existing destination and manual-resolution reason rather than silently omitting the new conflict data.
- Album metadata acceptance now updates proposal state after each successful accept. If an accept response is lost or a later accept fails, the UI re-reads server-side proposal states and exposes only safe remaining actions; it does not pretend an already accepted proposal is still restorable.
- CI run #1434 (commit 7a7db114) reported Go lint, Docker build and ZimaOS Compose validation passing; the Go test job was still running when this note was written. Follow-up UI and mirror-planning changes have their own workflow runs and must be validated on the latest branch head.
- No release image has been published. Merge/release remains blocked until the latest head passes all CI jobs and the remaining album metadata failure/recovery tests are completed. Live ZimaOS/Navidrome behaviour still requires deployment verification.


### PR #31 continuation — stale-plan rollback safety (2026-12-20)

- A further review of the folder-repair journal found that an operation was being written to the rollback journal before its source/destination preconditions were checked. Re-applying an already-used plan could therefore cause rollback to treat an existing artist mirror as if the failed invocation had created it.
- Reordered apply so the operation's common preconditions are verified before the intent record is persisted; the journal is still durably written immediately before any possible filesystem mutation.
- Extended the artist-mirror stale-reapply regression test to verify that existing artwork remains byte-for-byte intact and that a subsequent scan is not blocked by a spurious recovery journal.
- Latest validation for this journal-ordering fix is running in CI run #1439; do not infer success from the earlier green runs. Publish remains blocked until this run and all follow-up checks pass.


### PR #31 continuation — duplicate destination protection and acceptance status clarity (2026-12-20)

- Folder repair now detects when multiple catalogue tracks would be moved to the same target path. It reports every conflicting source path, removes all conflicting move operations from the plan, and leaves all source files untouched for manual review.
- Added regression coverage for two tracks mapping to one destination; no conflicting move or unrelated artist-mirror operation is authorized.
- Album metadata acceptance and catalogue refresh failures now have separate user-facing outcomes. A catalogue refresh error after successful acceptance is reported as a refresh issue, not as an interrupted/failed acceptance.
- CI runs #1439 and #1440 passed all required PR checks (Go tests, Go lint, Docker build and ZimaOS Compose validation). The duplicate-destination changes and subsequent latest frontend changes are still awaiting their own latest-head CI runs.
- The release workflow publishes the consolidated multi-architecture GHCR image only after the integrated release-branch validation and required jobs pass. Do not publish from this feature branch; merge to the integrated release branch only after the latest PR checks are green.


## Follow-up — purge layout and orphan artist-folder cleanup

- Music Management's **Purge non-curated music** action is now independent of the selected catalogue view and scope. It is rendered in a dedicated, reserved action row so it cannot change the position or width of the filters/search controls.
- The catalogue view and scope filters remain horizontally grouped; the scope options do not wrap independently.
- Folder Structure Repair now removes a non-curated artist directory only when there is no corresponding curated artist directory and there are no files anywhere in the non-curated artist subtree. Artwork, hidden files, ordinary files and symlinks all preserve the artist folder.
- Empty nested directories in a qualifying orphan artist subtree are planned as individual non-recursive removals and applied deepest-first. Each directory is revalidated as empty immediately before removal; no recursive deletion is used.
- Added regression coverage for orphan artist cleanup, preservation when files/artwork/hidden files exist, and preservation when a curated counterpart exists.
- PR #32 was merged into `release/integrated-phase3-music-management` as commit `0b6a698c2dce3c4fb4cdf5c47a544629625429ee`. Its latest-head Go tests, Go lint, Docker build and ZimaOS Compose/bootstrap validation all passed; the integrated release workflow then passed its additional integrated Go test and Docker build gates before publishing the consolidated image.


## Follow-up — dedicated artist metadata repair

- The library-integrity response now includes catalogue-indexed tracks whose artist-credit review flag is set, with track path/title, complete primary artist credit, album title/artist credit and the stored MusicBrainz review reason. The query is tenant-scoped and skipped when the optional catalogue database is unavailable, so file-based Metadata Repair remains usable in database-disabled mode.
- Added a collapsible **Artist metadata repair** block after artwork/romanisation findings and immediately before **Tracks needing metadata attention**. It lists only flagged tracks and supports per-track inspection, editing and preview of primary artist and album-artist credits, plus secondary/contributor credits (original/romanised/translated/alternative artist, sort credits, performer, composer, conductor, lyricist, arranger, remixer, producer, engineer, writer, orchestra, ensemble, soloist and MusicBrainz artist IDs).
- MusicBrainz alternatives remain optional, read-only suggestions; incomplete provider responses show the outage reason without applying partial candidates. Manual edits are supported independently of MusicBrainz availability.
- Each repair uses the existing backup-backed preview → apply → accept/restore workflow. Accepting changes starts a catalogue scan so artist relationships and the review flag can be recalculated.
- Removed the artist-credit warning badge/reason from Music Management track rows and detail cards; the warning is now presented in Metadata Repair where it can be acted upon.
- CI run 50557136352 passed the frontend production build, full Go test suite, Docker build and ZimaOS Compose/bootstrap validation. Go lint identified one unchecked SQL rows-close return; this was corrected in commit 12d7b6154c789f9d0565bd2be604df53ce74ccb9. A fresh lint run on that correction is still required.


## Follow-up — embedded artwork previews in Artist metadata repair (2026-12-20)

- Added the catalogue track ID to each database-backed artist-credit integrity finding. The ID is returned only with the existing tenant-scoped catalogue query and is used to request the existing authenticated track-artwork endpoint.
- Artist metadata repair cards now display the same 48×48 track-art thumbnail treatment used in Music Management. The endpoint prefers the embedded image from that exact audio file and falls back to the album cover sidecar when available; missing artwork hides the thumbnail without breaking the repair card.
- The repair editor, MusicBrainz research, backup-backed preview/apply/accept/restore flow, and database-disabled behaviour are unchanged.
- Automated validation is pending on this focused branch. Do not publish a replacement image until frontend build, Go tests, Go lint, Docker build and ZimaOS Compose/bootstrap checks pass.

## Next implementation priority — daily-jams duplicate-check bypass (reported 2026-12-20)

- The scheduled `daily-jams` playlist run saved 25 tracks and proceeded to download tracks that the user reports are already present in the curated library (including `DYNA MIND`, `AIZO`, `IRIS OUT`, and `PSYCHO`). Other examples include Ado tracks and `最低界隈 - Saitei Kaiwai`.
- The supplied logs show the Navidrome/Subsonic matching stage reporting 0 matched / 25 unmatched before downloads. The later post-download refresh still reported 0 matched / 20 unmatched; MBID fallback returned raw candidates but 0 eligible candidates. The playlist was then refused because no tracks matched the Navidrome library.
- Next step: trace the complete scheduled-playlist path from playlist ingestion through local catalogue/curated-file duplicate detection, Navidrome index matching, MBID fallback and download authorization. The current behaviour is not acceptable: an existing curated track must be recognized as already owned and must never be downloaded again merely because Navidrome candidate scoring or indexing fails.
- Add regression tests using the reported examples and variants with romanised/Japanese titles, punctuation, alternate artist credits, and MusicBrainz IDs. Verify duplicate detection against the tenant's actual curated and non-curated files/catalogue independently of Navidrome's search result eligibility; treat Navidrome matching as playlist-link resolution, not the sole gate that prevents duplicate downloads. Preserve safe behaviour when the catalogue DB is unavailable, and do not weaken matching so unrelated tracks become false positives.
- This is the next priority after the current UI confirmation fix. No duplicate-detection implementation has been made in this entry.

## Follow-up — Music Management curate confirmation dismissal (2026-12-20)

- Fixed the row-level **Curate** confirmation state so it dismisses when the user clicks/taps anywhere outside the active confirmation button, rather than remaining stuck until another Curate button is selected.
- Pressing Escape also dismisses the pending confirmation. Clicking the active confirmation button itself is excluded from outside-click dismissal so the second click can still confirm the curation.
- Automated frontend build and regression validation are pending on the current feature branch.


## Follow-up — Library Integrity scan resource spike and blank-screen failure (reported 2026-12-20)

- User reports that starting **Scan library integrity** causes the entire Explo screen to go blank partway through the scan; reloading the page restores navigation.
- Initial code trace found that near-duplicate candidate indexing generated both a full title-only bucket and a title+artist bucket. Common titles therefore joined unrelated artists into potentially very large candidate groups. The subsequent duration-clustering implementation compared every pair in each bucket, making this stage quadratic and capable of consuming excessive CPU during a large library scan.
- Fix in progress: remove the unsafe title-only candidate bucket (retain MusicBrainz ID, ISRC, and normalized title+artist identities) and replace pairwise duration unions with an equivalent sorted linear sweep after sorting. This preserves transitive duration grouping while reducing clustering from O(n²) to O(n log n).
- Regression coverage adds cross-artist same-title isolation and a 10,000-track duration-clustering case. The scan must complete without creating giant unrelated-artist candidate groups.
- Root-cause confidence is provisional until the new tests and a large-library runtime scan pass. Frontend/browser and ZimaOS runtime validation remain necessary before publishing an image.


### Additional scope for PR #37 — Direct video-link downloads

- Add a dedicated **Download from URL** workflow as a separate option in the download interface, independent of the existing **Single-track search** and **Multi-track search** modes.
- Accept both YouTube Music links (for example, `music.youtube.com/watch?v=...`) and regular YouTube video links (for example, `youtube.com/watch?v=...` and supported equivalent share URLs).
- The user pastes a URL and explicitly starts the download; Explo should resolve and download the exact linked recording/video audio rather than silently substituting a search result.
- Keep this workflow distinct from single/multi search selection, result cards, and their selection state. Do not make URL downloads an implicit part of either search mode.
- Validate supported URL hosts and video identifiers, reject malformed or unsupported links with a clear UI error, and preserve the existing tenant storage isolation, metadata/integrity handling, and already-in-library safeguards.
- Add backend and frontend regression tests for both URL families, malformed URLs, and ensuring URL mode does not interfere with single- or multi-track search state.
- Implementation is now in progress on PR #37: a dedicated authenticated endpoint validates individual HTTPS YouTube/YouTube Music video links, extracts metadata from the pasted URL with yt-dlp (without playlist expansion), verifies the returned video ID, and queues that exact ID through the existing tenant-scoped reviewed-download pipeline. Frontend mode and URL state are separate from single/multi search. Regression tests cover accepted URL variants and malformed/unsupported links.
- Remaining validation: CI, browser interaction, a live exact-video download, duplicate-warning confirmation, and tenant-isolation checks. Keep PR #37 open until these pass.


### Additional scope for PR #37 — Full manual title override during downloads

- Add an optional manual title override to the download workflows (including the existing single-track and multi-track download flows, and the new direct URL workflow where applicable).
- The override must allow entering the **entire final track title**, not merely the text after a hyphen or the alternative/romanised-title suffix.
- When supplied, treat the entered value as the complete title and do not prepend, append, split, or otherwise combine it with the automatically detected/original title. Preserve the existing title/translation/romanisation fields separately where appropriate so the override does not silently destroy other metadata.
- Make it clear in the UI that this is a full-title replacement; leave the automatically proposed title unchanged when the override is empty.
- Add regression tests for titles with and without hyphens, including non-Latin titles, and verify that the exact manually entered full title is persisted through the download pipeline.
- This is added scope for PR #37 and is not yet implemented; keep the PR open until this control and the other requested PR features are implemented and validated.


### PR #37 implementation progress (2026-12-20)

- Implemented the separate **Download from URL** UI mode and authenticated API route for HTTPS YouTube and YouTube Music individual video links. URL validation accepts watch, youtu.be, shorts, embed, and live video forms; rejects unsupported hosts, non-HTTPS URLs, malformed IDs, and playlist-only links.
- Direct URL metadata is extracted from the pasted link itself with yt-dlp, playlist expansion is disabled, and the extracted ID must exactly match the validated URL ID. The resulting track is queued using the existing download queue, tenant duplicate checks, run lock, and managed storage safeguards.
- Implemented full manual title override end-to-end for selected search downloads and direct URL downloads. The full title is used verbatim (after trimming outer whitespace), not combined with the detected title or alternative suffix. Original title/romanisation remain available in metadata.
- Added backend URL parser tests, title override validation/preservation tests, and a queue-loading test. CI and browser/live-download validation are pending; do not merge or publish until they pass.

- Follow-up integrity fix: full-title overrides are now carried on the runtime track model and explicitly take precedence during MusicBrainz enrichment. This prevents a successful recording match from silently restoring the canonical/source title after the user entered a complete replacement. Added a regression test for a hyphenated mixed-script title while retaining the original title and romanisation metadata.

## PR #38 scope — metadata editing, filename control and unresolved integrity/artist-tag defects (2026-12-20)

This scope is based on the user's latest runtime feedback after PR #37 was merged. These are implementation requirements for PR #38, not claims that the defects are already resolved.

### 1. Move full-title and filename overrides into the search metadata & cover dropdown

- In both **Single-track search** and **Multi-track search**, place the full track-title override and filename override inside the existing per-track **Metadata & Cover** dropdown/editor.
- Remove the separate full-title override box currently displayed above the rest of the search/download interface. Do not duplicate the controls in a second location.
- The full-title override replaces the entire final track title, including any source title, romanisation, translation or hyphen-separated suffix; an empty value leaves the proposed title unchanged.
- Add a distinct filename override that controls the output audio filename without unintentionally changing the embedded track title. Define and document whether the extension is managed by Explo; validate the supplied filename as a safe basename and preserve the selected audio format/extension.
- Keep edits scoped to the individual selected track and preserve them when search results are added, collapsed/expanded, or selections are retained across subsequent searches.
- Ensure both single- and multi-track request payloads, queued download records and final file-writing code persist and apply the correct overrides. Existing-library duplicate detection must continue to use source/library identity rather than allowing a changed display title or filename to conceal a duplicate.
- Tests: single and multi selection editing; dropdown open/close and retained state; empty and populated overrides; Unicode, punctuation and hyphenated titles; filename sanitization, extension handling, collisions and tenant-root/path traversal protection.

### 2. Complete metadata editing for direct YouTube / YouTube Music URL downloads

- Keep **Download from URL** as its own workflow, separate from Single-track and Multi-track search.
- After resolving the exact pasted video URL, expose editable metadata for the track before download. The user must be able to manually change all metadata fields supported by Explo's download/tagging pipeline, rather than only the title.
- Provide a **Metadata lookup** action that accepts a manually entered song name and artist and searches for matching metadata. Show returned candidates for review; do not silently substitute another recording or change the exact video/audio source selected by the pasted URL.
- Allow the user to apply a chosen lookup result as a starting point and then manually edit the fields before confirming the download. Clearly distinguish source-video information, lookup suggestions and the final user-approved metadata.
- The final approved metadata must be authoritative throughout the pipeline: embedded audio tags, catalogue records, artist/album directory names, final folder hierarchy, and track filename where the corresponding field is used. Do not use stale URL-extracted artist/album values for path generation after the user has changed them.
- Preserve tenant isolation, duplicate detection, safe path-component validation, collision handling, backups/recovery behaviour and exact-video download semantics.
- Tests: direct URL metadata editing; lookup by manually entered song + artist; candidate selection; lookup failure/partial results; edited artist/album used consistently in tags, catalogue and paths; path traversal and collision rejection; exact source video remains unchanged.

### 3. Reproduce and actually resolve Library Integrity scan blank-screen failure

- The user confirms that the Library Integrity scan still blanks the entire Explo screen during scanning; the PR #37 candidate-group/duration-clustering optimization has therefore not yet demonstrated a user-visible fix. Treat this as an unresolved defect, not as fixed by the prior algorithm change.
- Reproduce with a representative large library and capture browser console errors, failed API requests, server logs, scan progress and resource usage. Determine whether the failure is caused by frontend rendering/state/stream handling, backend scan cost or memory growth, request timeouts, oversized responses, or an interaction between these.
- Audit the full scan lifecycle: start, progress updates, result delivery, cancellation/retry, errors and completion. A scan failure must leave the application shell/navigation usable and show an actionable error; it must never blank the entire page or require a manual browser refresh to recover.
- Keep expensive scan work bounded and incremental where needed; avoid giant candidate groups, quadratic comparisons, unbounded result payloads and frontend rendering of unnecessarily large result sets. Preserve correct duplicate semantics and do not hide findings merely to make the scan appear faster.
- Add regression coverage for large libraries, common titles across different artists, long-running scans, partial/API errors, stream disconnects and frontend state recovery. Verify a completed scan and a failed/cancelled scan both leave the UI navigable.
- Do not mark this resolved based solely on unit tests or CI. Record the actual representative-library browser/runtime verification result in this roadmap before declaring completion.

### 4. Correct Music Management artist-credit edits so final audio tags are overridden

- The user reports that changing an artist's credit in **Music Management** does not correctly override the artist metadata tags in the audio files.
- Trace the full edit path from the Music Management artist editor/API through catalogue persistence, metadata proposal generation, file-tag mapping, apply/accept/restore and subsequent library scans. Identify why the displayed/catalogue credit is not becoming the authoritative embedded artist credit.
- Ensure an accepted artist-credit edit updates the appropriate audio tags consistently (including primary artist and album artist where those are the fields edited), without unintentionally overwriting secondary/contributor credits or unrelated metadata.
- Ensure the edited credit remains authoritative after a rescan, metadata enrichment, curation move or later Music Management refresh; prevent stale catalogue/provider values from silently restoring the old credit.
- Apply changes through the existing review/backup/recovery safeguards. Show the exact affected files and tag fields before applying; support restore if any file or catalogue update fails. Handle multi-track albums and artist-wide edits atomically or with explicit per-file outcomes.
- Tests: tag read/write round trips for supported formats; primary artist vs album artist separation; artist-wide and album-scoped changes; multi-file partial failure and rollback; rescan persistence; MusicBrainz enrichment not overwriting an accepted manual credit; tenant isolation.

### PR #38 acceptance gates

- All four areas above have implementation and regression coverage; no requirement is considered complete merely because the UI control exists.
- Go tests, Go lint, frontend production build, Docker build and ZimaOS Compose/MariaDB bootstrap validation pass on the latest PR head.
- Browser/runtime verification confirms the search metadata dropdown behaviour, direct-URL metadata/path consistency, artist-tag persistence and Library Integrity scan recovery.
- Update this roadmap with exact test results and any remaining limitations. Do not claim the integrity scan or artist-tag defect fixed until the corresponding runtime checks pass.

### PR #38 initial UI correction — full-title editor placement (2026-12-20)

- Moved the existing per-track **Full track title override** control out of the separate **Selected for download** list and into that track's **Metadata & Cover** dropdown, under a dedicated **Download title** subsection.
- The selected-track list now remains a compact review/selection summary; users edit the title alongside the metadata and artwork for the corresponding search result.
- The existing per-track state and `fullTitleOverride` request field are retained, so the exact full-title override continues through the current download queue without changing the existing title semantics.
- **Filename override is not yet implemented.** It remains part of PR #38 scope and must be added beside the full-title control in this same dropdown, with backend validation and final filename application before this UI requirement is complete.
- Frontend build and browser interaction checks are pending on the updated PR head.


### PR #38 progress — search filename override and integrity scan investigation (2026-12-20)

#### Item 1 — filename override implementation added

- Added a per-track **Output filename (without extension)** control directly below the full-title override in the existing **Metadata & Cover** dropdown. It uses the same per-track options state, so it remains scoped to the selected source video and works in both Single-track and Multi-track search.
- The frontend now includes `filenameOverride` in the primitive download request payload. The authenticated backend validates it and stores it in the private queued-track JSON alongside the existing title override.
- The custom queue loader restores the value into `models.Track.FilenameManualOverride`; the YouTube downloader uses it when constructing the final managed audio filename.
- Explo owns the extension: the user enters only a basename/stem, and the configured audio extension is appended. The filename override does not modify embedded title metadata, artist/album directory naming, or duplicate matching. Empty input retains the existing generated filename.
- The final path still passes through the existing managed-path resolver and atomic no-overwrite reservation. Existing-file collisions therefore fail safely rather than replacing another track.
- Added backend validation/preservation tests and downloader filename/extension/path-traversal tests. **CI has not yet validated the latest commit; do not mark item 1 complete until Go tests, lint, frontend build and Docker/ZimaOS checks pass.**

#### Item 3 — integrity blank-screen investigation findings (not yet fixed)

- Confirmed the UI invokes one synchronous `POST /api/ui/library/integrity/scan` request. The handler runs `Scanner.Scan` inline with a ten-minute request timeout and returns the complete report only after the scan finishes; there is no progress stream, chunked result delivery or resumable scan job.
- The scanner first materializes the complete audio-file path list, then inspects files sequentially. Each inspected file is SHA-256 hashed and probed by a separate `ffprobe` process. It also retains in-memory hash groups, near-duplicate groups and report arrays during the same scan.
- The frontend does not receive partial scan progress. It sets a loading state, clears prior repair UI state, waits for the full JSON response, and only then renders the report. Therefore the currently visible loading state cannot distinguish slow per-file inspection, backend memory/CPU pressure, request interruption, or a later report-rendering failure.
- PR #37's candidate-key and duration-clustering optimisation addresses one quadratic duplicate-candidate path, but it does not bound total file-list/index/report memory, add progress/cancellation handling, or establish that the blank-screen symptom is fixed.
- **Root cause remains unconfirmed.** The next diagnostic step is to correlate a reproduction with browser console/network errors and ZimaOS container logs/resource usage. In particular, determine whether the container restarts/OOMs, the request returns a timeout/5xx, or a successful response triggers a frontend render exception. Do not label this resolved based on source inspection alone.

- Added structured diagnostic logging at scan request start/failure/report-ready and scanner traversal/inspection milestones (every 500 successfully inspected tracks), including elapsed time, candidate counts, issue counts, duplicate bucket counts and report sizes. This should distinguish a slow/stalled scan from a request timeout or a crash/OOM when correlated with the ZimaOS container logs. The instrumentation is diagnostic only; runtime reproduction is still required.


### PR #38 progress — direct URL metadata and artist-credit tag corrections (2026-12-20)

#### Item 2 — direct YouTube URL metadata editor and lookup added

- Replaced the title-only direct URL editor with editable track title, track artist, album, album artist, release date and genre fields, plus an expandable editor for identifiers and other supported tags (language, track/disc numbering, media, release type/status, MusicBrainz IDs, artist credits/sort names, original/romanised/translated/alternative titles and artist names, contributors, release country and ISRC).
- Added an explicit **Look up metadata by title and artist** action. It uses the existing read-only MusicBrainz preview endpoint, fills editable values and optional Cover Art Archive artwork, and leaves the user in control of every suggested value.
- Direct URL requests validate the metadata field allowlist, UUIDs, control characters, value lengths and artwork URL. The bounded request body was increased to accommodate the full editable form.
- Metadata overrides are persisted in the private download queue and restored to the track model. Track artist and album overrides are applied before the managed path is built, so they determine the final artist and album folders. The title override remains authoritative; the exact pasted video ID remains the download source; duplicate matching continues to use the original source metadata.
- Extra supported metadata fields are passed to the FFmpeg metadata writer. Added direct metadata validation and queue-to-model tests. Browser interaction and a real video download remain to be tested.

#### Item 4 — Music Management artist-credit correction added

- Music Management now submits both standard audio tags (`artist` / `album_artist`) and explicit credit tags (`artist_credit` / `album_artist_credit`) for each edited credit. This keeps the player-facing tags and the separate credit metadata in sync.
- Added explicit MP3 ID3 and Vorbis-comment tag mappings for artist-credit fields, with matching aliases for reading current values. The MP3 mappings now match the tags already emitted by Explo's normal download metadata writer.
- Manual artist-credit editing is now available without requiring a successful MusicBrainz research call. Research remains optional. Accepting a change refreshes the catalogue and reloads the edited track detail.
- Added mapping tests for MP3 and FLAC/Vorbis formats. A live file/tag round-trip and Navidrome verification are still required.

#### Item 3 — additional blank-screen diagnostics and frontend mitigation

- Added per-track slow-inspection warnings with separate hashing and ffprobe timings, plus progress and elapsed-time logging for the fingerprint phase. This covers the phase after all files have been inspected, which the earlier progress logs did not measure.
- Added timing for the post-scan artist-credit database query and response-write diagnostics, including encoded response bytes and client write errors. These measurements distinguish a slow individual file, a fingerprint-stage stall, a slow database query, an oversized report and a client disconnect.
- The frontend now renders bounded initial pages of each integrity-result category (100 rows per track section and 50 duplicate groups), with explicit **Show next** controls. This prevents a large completed report from creating thousands of interactive repair cards in one React render.
- This is a mitigation and diagnostic expansion, not a confirmed root-cause fix. A real reproduction with correlated browser console/network output and ZimaOS logs is still required to determine whether the screen loss occurs during scanning, response delivery or React rendering.

**Validation status:** latest PR #38 code has not yet completed CI. Do not treat items 1, 2 or 4 as fully verified until Go tests, lint, frontend build, Docker build and ZimaOS Compose validation pass. Runtime video download, artist-tag round-trip and large-library integrity scan verification remain outstanding.

- CI verification update: the full Go tests, Go lint, frontend production build, Docker build and ZimaOS Compose/bootstrap validation all passed on PR #38 commit `2287193f1d604b279a53506704e4277a1f6319b6` (workflow [50628941428](https://github.com/t9511891-star/Explo/actions/runs/50628941428)). The additional MusicBrainz release-track ID writer/test also passed on commit `68372e7b506ce8289952a96e7c6791ae53c9a22f` (workflow [50628918739](https://github.com/t9511891-star/Explo/actions/runs/50628918739)). The subsequent scan-boundary reset-key change is undergoing its own full CI run. CI does not include live ZimaOS deployment or browser/runtime smoke tests.

- Final code CI update: the full validation matrix passed on PR #38 code commit `70046675a6e9c0ece00ef9ec3576f4e7836e8c73` (workflow [50629004377](https://github.com/t9511891-star/Explo/actions/runs/50629004377)): Go tests, Go lint, frontend production build, Docker build and ZimaOS Compose/bootstrap validation. The subsequent `ROADMAP.md`-only commit does not change application code. Live ZimaOS deployment smoke tests remain skipped for pull requests.

- Additional item 4 correctness fix: the catalogue scan endpoint returns immediately with HTTP 202 and a queued scan ID; it does not wait for the scan to finish. The Music Management accept/restore handlers now poll that exact scan ID until completion (or failure/timeout) before reloading the track detail. This avoids displaying stale artist-credit data immediately after a successful tag write or restore.

- Additional item 3 containment: Find Tracks is now wrapped in a page-level React error boundary in Settings, while the integrity report has its own more specific boundary. A render exception in the report or in the Find Tracks component should display the error and keep the application shell/navigation available instead of taking down the entire screen. Both boundaries log the component stack to the browser console.


### Post-PR #38 runtime follow-up — Find Tracks artwork import (2026-12-20)

- ZimaOS testing of the published PR #38 image exposed a frontend render error in the Library Integrity report: `musicCatalogArtworkURL is not defined`. The report referenced the catalogue artwork URL helper but `MusicSearch.jsx` had not imported it. This is a separate frontend defect from the still-unconfirmed scan execution/runtime issue.
- Added the missing named import from `../lib/api` in `MusicSearch.jsx`. The helper is already exported by the shared API module and imported/used by Music Management.
- This fix removes the known `ReferenceError` that prevented Find Tracks from rendering the report. It does **not** establish that the integrity scan itself completes successfully; that still requires another ZimaOS scan and correlated backend logs.
- Validation and image publication for this follow-up are pending. Do not update ZimaOS until the integrated image containing this follow-up commit is published.


### Metadata Repair placement and artwork import follow-up (2026-12-20)

- Fixed the confirmed Find Tracks report-rendering exception by importing the existing `musicCatalogArtworkURL` helper in `MusicSearch.jsx`.
- Moved Folder Structure Repair out of Music Management and into Find Tracks → Metadata Repair, directly between **Library integrity & metadata repair** (including **Scan library integrity**) and **Repair existing music**, as requested.
- Extracted the existing folder-repair scan, proposed-operation review, path-collision display, artwork-conflict comparison/choice controls, and selective apply/rescan workflow into a dedicated `FolderStructureRepair.jsx` component. The existing API operations and review semantics are retained; only ownership/location in the UI changed.
- Removed the former Folder Structure Repair panel and its state/handlers from Music Management to avoid duplicate entry points.
- CI and browser/runtime validation for the extracted component and the renewed Library Integrity scan are pending. The missing-import fix is confirmed by source inspection, but successful scan execution still needs ZimaOS verification.


### Metadata Repair — artwork preview and structured artist credits (2026-12-20)

- Root cause of the missing previews: Library Integrity's scanner reports tenant-relative paths but deliberately does not populate the catalogue database's `Track.ID`. The previous UI incorrectly called the catalogue-ID artwork endpoint with that absent ID, so the browser could only show a broken/hidden image.
- Added an authenticated `GET /api/ui/metadata/repair/artwork?path=...` endpoint that resolves the track strictly inside the authenticated tenant's music root, rejects traversal and symlink targets, extracts its embedded cover with FFmpeg, and falls back to known folder-cover sidecars. It does not depend on the MariaDB catalogue being available.
- Added path-based artwork URL generation and a visible fallback tile. Romanisation, missing-artwork, missing-metadata, artist-credit and duplicate entries now show the corresponding track cover where one exists; the artwork-repair section can show a suggested provider cover instead. Failed image requests remain visible as “No cover” rather than silently hiding the element.
- Replaced the single artist-credit textareas in Library Integrity's artist repair editor with structured primary-artist rows and optional secondary/featured-artist rows. Users can add/remove primary artists and add featured artists with `feat.`, `featuring`, `ft.`, `with`, `vs.`, `presents`, or a custom affix.
- Existing artist-credit text is initially preserved as one exact entry; punctuation is never parsed as an artist separator. For example, `Aiobahn +81 & DEMONDICE` is not auto-split. Users can explicitly switch the preserved existing credit into separate blank rows before entering distinct artists; the original tags remain untouched until a non-empty replacement is entered and previewed. Empty rows do not enter the proposed credit, and adding a blank row alone does not submit a metadata change.
- The editor composes only non-empty names into the existing player-facing `artist` / `artist_credit` and `album_artist` / `album_artist_credit` tags. It retains the existing preview → backup-backed apply → accept/restore workflow. The backend already rejects proposals that produce no actual tag changes, preventing no-op remuxes.
- **Integrity limitation:** the existing metadata model stores artist credits as strings. Per-artist MusicBrainz IDs and format-native multi-value artist arrays are not yet represented independently. The editor must not imply that individual MBIDs are saved. Verify MP3, FLAC/Vorbis and Opus round-trips before release.
- Added backend tests for sidecar fallback, traversal rejection and symlink rejection. The final PR CI run passed the frontend production build, full Go test suite (including the new artwork handler tests), Go lint, Docker image build, and ZimaOS Compose/MariaDB bootstrap validation. ZimaOS runtime artwork and audio-tag round-trip acceptance tests remain pending.

### Playlist Management — Subsonic/Navidrome API integration direction (2026-12-20)

- **Decision / implementation direction:** Prefer managing Navidrome playlists through its supported Subsonic-compatible REST API rather than maintaining a parallel playlist representation that Navidrome clients cannot see or synchronize.
- Navidrome documents support for `getPlaylists`, `getPlaylist`, `createPlaylist`, `updatePlaylist` and `deletePlaylist`. These provide the expected list/read/create/rename/update/delete operations; playlist changes are restricted to the playlist owner or an administrator. Smart playlists are read-only. See the [Navidrome Subsonic/OpenSubsonic API documentation](https://www.navidrome.org/docs/developers/subsonic-api/).
- **Next implementation work:** inspect Explo's existing Subsonic client and authentication/configuration, then add a dedicated playlist client/service using the authenticated user's Navidrome session. Resolve Explo catalogue tracks to Navidrome song IDs before writing; never assume Explo track IDs are interchangeable with Subsonic IDs.
- Support create, list, read, rename, add/remove/reorder tracks, and delete. Use the API's update semantics carefully: removals use zero-based indexes from the current playlist state, then additions are applied. Avoid destructive full replacement when a targeted update is possible.
- Preserve tenant isolation: each Explo user's playlist operations must run under that user's Navidrome identity/permissions, and must not expose or modify another user's private playlists. Respect owner/read-only status and surface authorization failures clearly.
- Add integration tests against Navidrome for playlist ownership, public/private visibility, empty playlists, duplicate tracks, ordering, rename, add/remove, deletion, stale playlist state and partial API failures. Confirm that changes made in Explo appear in Navis/other Subsonic clients and vice versa.
- This is a roadmap decision and investigation target, **not yet implemented or runtime-verified**. Keep the existing playlist reliability/matching work as a prerequisite; verify track-ID resolution and matching before enabling playlist writes.


**2026-12-20 — YouTube Music artwork authentication root cause identified and corrected in branch `fix/tenant-ytmusic-artwork-auth`.** The web-settings handler stores browser headers in the authenticated tenant's `config/browser.json`, but Metadata Repair previously constructed its authentication path from the server-wide `WebDataDir` (or `YTMusicAuthFile`) instead of that tenant's `DataRoot`. Find Artwork therefore reported that authentication was missing even when the account had configured it. The fix resolves `config/browser.json` beneath the authenticated tenant data root using `tenant.ResolveWithinRoot`; it does not fall back to a global file, preserving account isolation and symlink/traversal protections. Regression tests cover distinct per-account paths and symlink escape rejection. CI and runtime verification are pending.

**2026-12-20 — Playlist Management Subsonic/Navidrome investigation.** Navidrome implements the required Subsonic playlist operations (`getPlaylists`, `getPlaylist`, `createPlaylist`, `updatePlaylist`, `deletePlaylist`), so Navidrome should remain the authoritative playlist store; Explo should not maintain a second independent playlist database. The API returns a user's own playlists plus public playlists from other users (administrators see all), and only owners/administrators can modify a playlist. Smart playlists are read-only through these CRUD operations. Existing Explo code already has Subsonic search/publish primitives, but no complete Music Management playlist CRUD UI. Important safety finding: current `SearchPlaylist` selects the first playlist with a matching name without checking its owner, while `CreatePlaylist` uses that ID to replace its song list. This must be corrected before reusing the publishing path for user-facing management: match by exact playlist ID where supplied; otherwise only reuse a playlist owned by the authenticated Navidrome account, never a public playlist owned by someone else. The management implementation must support ordered song IDs, rename/comment/public visibility, add/remove by zero-based pre-update index, deletion with confirmation, read-only/smart-playlist handling, and explicit error reporting for ownership/permission failures. Resolve Explo catalogue tracks to Navidrome song IDs through tenant-scoped matching; never send Explo track IDs or provider IDs as Subsonic `songId` values. Treat failed/unmatched tracks as visible skipped items and never silently replace a playlist with an incomplete or empty match set. Tenant account credentials and Navidrome ownership are the authorization boundary; no cross-tenant private playlist discovery or mutation; public playlists surfaced by Navidrome remain visible but read-only. API source: Navidrome Subsonic/OpenSubsonic documentation, https://www.navidrome.org/docs/developers/subsonic-api/.


## 2026-12-20 — Navidrome Playlist Management implementation

The user clarified the navigation hierarchy: the existing top-level **Music Management** section is to contain two internal tabs, **Music Management** (the current catalogue/library management view, including its existing track/album/artist tools) and **Playlist Management**. **Find Tracks** remains a separate top-level section; it is not a sibling tab inside Music Management. Metadata Repair remains within Find Tracks as it is today.

Implementation branch: `feature/navidrome-playlist-management`, based on the tenant-scoped YouTube Music authentication fix branch so the preceding work is retained. The implementation uses Navidrome's Subsonic API as the authoritative playlist store; there is no separate Explo playlist database.

Current implementation scope:
- Nested Music Management / Playlist Management tabs within the existing Music Management top-level section.
- Tenant-scoped Subsonic client built only from the authenticated user's private `.env` configuration; no global credential fallback.
- List visible playlists and inspect full ordered contents; playlists owned by another user or marked read-only are view-only.
- Create, rename, update description/public visibility, add and remove tracks, reorder tracks, and delete playlists.
- Track additions are selected from Navidrome's own tenant-filtered search results and use real Navidrome song IDs, never Explo catalogue/provider IDs.
- Removal indexes are validated against the current playlist snapshot; API writes are incremental and do not replace a playlist with an incomplete search result set.
- API key authentication is supported alongside the existing Subsonic token/salt authentication.
- Permission helper tests cover owner, non-owner, read-only and missing-identity cases.

Validation still required before merge/release: Go formatting/lint/tests, frontend lint/build, GitHub Actions, and runtime verification against Navidrome. Verify create/edit/add/remove/reorder/delete and confirm changes are visible in Navis. Verify public playlists from other users remain read-only and account A cannot see or mutate account B's private playlists. Smart playlists remain read-only in this first CRUD implementation; support for Navidrome-specific smart-playlist management is a separate follow-up.


**Implementation hardening:** playlist create/add endpoints now validate submitted song IDs server-side through Subsonic `getSong` and the existing tenant-root file filter. This prevents a caller from bypassing the UI and injecting another tenant's Navidrome song ID. New additions are limited to 100 per request; existing entries may be reused when reordering the playlist. Normal add/remove/reorder operations preserve the existing playlist description and visibility unless those fields are explicitly submitted.


**Existing scheduled-playlist publishing hardening:** `SearchPlaylist` now resolves an existing playlist by exact configured ID when present and verifies it belongs to the authenticated Navidrome username and is writable. Without a configured ID, name-based reuse only selects a writable playlist owned by that same username. A same-name public/private playlist owned by someone else is never reused or overwritten; a configured ID that is missing or belongs to another account fails closed. Regression tests cover same-name cross-owner playlists, wrong-owner IDs and read-only smart playlists.


### Playlist Management runtime failure and UI/romanisation follow-up (2026-12-20)

The first published Playlist Management build exposed a runtime failure when listing playlists: the Subsonic request could not be initialized. The previous request builder concatenated the configured server URL and API path as raw strings. Replaced that with parsed URL construction: validate an absolute HTTP(S) server URL, preserve reverse-proxy base paths and existing query parameters, accept either a server-root URL or one already ending in `/rest`, and encode the endpoint/authentication query parameters independently. Added focused tests for root URLs, reverse-proxy paths, preconfigured `/rest` URLs, query parameters and malformed base URLs. The handler continues to use only the authenticated tenant's own Navidrome configuration and credentials.

The Music Management / Playlist Management navigation now uses the same underline-tab pattern, typography, spacing and active/inactive colours as Find Tracks / Metadata Repair. The previous pill/button-style switch was inconsistent with the explicit reference UI and is removed from this parent navigation.

Added an **Extract romanisation from title** action above the romanisation input and preview action in Library Integrity. It detects a spaced title separator (for example, `チンチロリズム - CHINCHIRO-RHYTHM`) and places the suffix into the editable romanisation field. The separator must have whitespace around it, so hyphens within a word such as `CHINCHIRO-RHYTHM` remain intact. Extraction only fills the field; it does not write tags. The existing preview, backup-backed apply, and explicit accept/restore workflow remains required.

**Validation status:** source changes and targeted Go regression tests have been added. CI must pass before publishing a replacement integrated image. After publication, re-test playlist listing against the configured Navidrome URL and verify the updated tab styling and romanisation extraction in ZimaOS. If playlist listing still fails, the new URL validation should now return a specific configuration error rather than the generic remote-endpoint initialization message; use that error to identify the remaining configuration issue.


### Navidrome bare LAN URL and persistent integrity repair workspace (2026-12-20)

- Fixed Subsonic URL construction for Navidrome settings entered as a bare host and port (for example, `192.168.2.14:4533`). When no URL scheme is supplied, the client now defaults to `http://`; explicit HTTP/HTTPS URLs and reverse-proxy base paths remain supported.
- Added regression coverage for a bare LAN host/port and verification that it resolves to the expected HTTP host.
- Metadata Repair now retains the library-integrity report and its active search/filter results after a track proposal is accepted or restored. The affected proposal status updates in place, allowing the user to continue repairing other tracks without rerunning the full integrity scan after each song.
- Full runtime verification against the user's Navidrome instance and frontend test suite remain pending.


### MusicBrainz 503 resilience follow-up (2026-12-20)

- Tightened the in-process MusicBrainz request interval from exactly one second to 1.1 seconds to leave scheduling/network jitter margin below the documented one-request-per-second-per-IP limit.
- Added bounded retries for HTTP 429, 502, 503 and 504 responses, using exponential backoff and honoring a valid `Retry-After` header. Each retry returns through the shared request pacing gate; context cancellation interrupts both pacing and backoff.
- Kept failed artist research explicitly incomplete after retries are exhausted; failed lookups are never converted into negative artist-match evidence or partial candidate lists.
- Updated Explo's HTTP User-Agent contact URL to identify the maintained fork rather than the original upstream repository.
- Added tests for recovery after temporary 503 responses, retry pacing delays, Retry-After handling and the identifying User-Agent.
- Important limitation: the limiter is process-local. Multiple Explo instances or unrelated applications sharing the same public IP can still collectively exceed MusicBrainz's per-IP limit; this implementation reduces Explo's own contribution but cannot coordinate unrelated clients.


### Playlist Management — track-search path resolution follow-up (2026-12-20)

- Runtime feedback after the first ZimaOS deployment confirms that playlist listing, creation and deletion work, but the **Add tracks** search returns no usable results. Playlist Management is not considered complete until selecting and adding tracks works end to end.
- The playlist search reused the regular Subsonic library matcher, which applies Explo's tenant-root file filter to the `path` field returned by `search3`. Some Subsonic-compatible servers omit that path from search-result song objects; those otherwise valid results are consequently rejected by the tenant filter.
- Updated the dedicated Playlist Management search to resolve a missing search-result path through the authenticated account's `getSong` endpoint before applying the existing tenant-root filter. Results that cannot be resolved to a file path, whose returned song ID does not match the requested ID, or whose path is outside the tenant's allocated music root remain excluded. This preserves tenant isolation rather than bypassing it.
- Added a regression test where `search3` omits the path and `getSong` supplies a valid tenant-local path. CI must validate the change before publication.
- Added path resolution for `search3` results that omit paths, plus a diagnostic that distinguishes failed `getSong` lookups from paths rejected by tenant-root verification. The latest message now points to mount mapping/library access rather than implying Navidrome returned no matches.
- Playlist create/update requests now de-duplicate repeated Navidrome song IDs while preserving selection order; update validation already excludes songs present in the playlist, and the write path now uses that filtered set.
- Added a unit test for stable ID de-duplication and blank-ID rejection.
- **Status:** implementation and regression coverage are on `feature/metadata-repair-artist-reconciliation`; CI and a fresh ZimaOS/Navis runtime test are pending. Do not mark Playlist Management complete until the user can search, select, add, refresh and see tracks in Navis.


### Artist reconciliation preview and playlist add/reload validation follow-up (2026-12-20)

- Expanded Find Tracks → Metadata Repair → Duplicate artist identities so each duplicate identity includes a record-level preview of its linked tracks and albums (title, album where applicable, and tenant-relative path), in addition to aggregate counts and MusicBrainz ID.
- The reconciliation confirmation now includes the source and canonical artist IDs, affected record counts, and a sample of the actual track/album records before the user confirms reassignment. The preview is read-only; no references change until explicit confirmation.
- Preview queries are tenant-scoped through the authenticated tenant database. Each query is bounded to the first 100 records per artist, while the UI reports the full affected counts and indicates when the preview is truncated. The initial identity result set is closed before preview queries are run to avoid holding a pooled DB connection during the per-artist reads.
- Fixed the post-reconciliation status message being cleared when the duplicate list refreshed; the success message is now set after the refreshed list returns.
- Added MariaDB integration coverage asserting that duplicate identity discovery returns the expected linked track and album details.
- Added a mocked Subsonic workflow test that exercises playlist Add Tracks end to end at the client/API boundary: search3 hit without a path → authenticated getSong path resolution → tenant-root validation → updatePlaylist with the Navidrome song ID → getPlaylist reload confirming the added entry. This specifically guards against accidentally passing Explo catalogue/provider IDs or skipping tenant path validation.
- **Validation boundary:** GitHub Actions must pass on the final branch commit before the image is published. The mocked Subsonic workflow validates the complete request sequence, but it does not replace a live ZimaOS/Navidrome/Navis acceptance test; the published test image is where the real account, mount mapping, playlist visibility and Navis synchronization must be confirmed.

### Next in line — Navidrome account permissions for playlist track search (2026-12-20)

- **Observed runtime failure:** Navidrome search found a song for `game`, but Playlist Management rejected it because its resolved path did not pass Explo's tenant-root verification (`path lookups failed: 0; paths rejected by tenant-root verification: 1`).
- **Requested direction:** investigate using the authenticated user's Navidrome account/library permissions as the primary user-facing filter for which tracks may be selected and added. The authenticated Navidrome account should determine which songs that user is allowed to access; do not require every permitted song to be physically located beneath a separately configured per-tenant folder if the deployment intentionally exposes a shared library through Navidrome.
- **Security requirement:** do not simply remove tenant isolation or trust an arbitrary search result. Define and test an explicit authorization model that combines the authenticated Navidrome identity and its library visibility with Explo's tenant ownership boundaries. A user's permitted library must never grant access to another Explo tenant's private data or playlists. If a deployment uses shared music storage, document how account-level Navidrome permissions safely authorize access to it. Resolve song IDs through the authenticated account and continue validating that the returned song ID matches the requested ID.
- **Acceptance tests:** cover a permitted track outside the tenant's dedicated folder, a track hidden from the authenticated Navidrome account, cross-tenant/private content, missing or mismatched song IDs, unresolved paths, and shared-library mounts. The `game` search case must succeed only when the authenticated account is authorized to access that song under the chosen policy.
- **Status:** implementation in progress on `feature/navidrome-account-library-and-confirmation-modal`.
- **Implementation direction:** Playlist Management search and server-side song-ID validation now use the authenticated Navidrome account's `search3`/`getSong` visibility as the track authorization boundary. A permitted shared-library track no longer has to resolve beneath the tenant's private download root. Results still require a non-empty song ID, a resolvable path, and an exact ID match during add validation.
- **Isolation retained:** each Explo tenant continues to use its own stored Navidrome configuration; playlist listing and mutation remain scoped to that account, and playlist edit/delete remains restricted to the authenticated owner. This deliberately allows shared tracks only when the configured Navidrome account itself can access them; a guessed ID hidden from that account must fail validation.
- **Tests added:** account-visible shared track outside `MusicRoot` is accepted; a song ID hidden from the authenticated account is rejected. The broader multi-tenant integration matrix and CI run remain outstanding.

### Next in line — Replace browser confirmation with the app's modal dialog (2026-12-20)

- Replace the browser-native confirmation popup used by the affected workflow with the application's existing styled modal/popup component and interaction pattern.
- Preserve the current confirmation behavior and backend operation, which has been reported to work correctly. This is a UI-only improvement: keep the same explicit confirmation step, clear action context, cancel path, and success/error handling; do not alter merge/reconciliation semantics.
- **Status:** implementation in progress on `feature/navidrome-account-library-and-confirmation-modal`.
- **Implemented target:** the Settings page's **Reset all settings** action now uses an in-app alert dialog rather than browser-native `confirm()`/`alert()`. It explains the impact, provides Cancel/Reset actions, shows failures inline, and prevents duplicate submissions while reset is running. The reset API operation and reload flow are unchanged.



## 2026-12-21 — Automatic-run duplicate prevention and Navidrome saved-jam sync

- **Duplicate prevention:** changed the shared BestMatch path used by automatic runs so an exact normalized track-title + primary-artist match in the connected library is definitive evidence that the song already exists. The check is case-insensitive for artist credits and ignores album and duration differences, so copies in either curated/ or non-curated/ suppress another download. It also bypasses the configurable fuzzy threshold for this exact pair; unrelated artists or merely similar titles do not match.
- **Playlist reuse:** existing Subsonic song IDs are retained on matched tracks. The normal run pipeline therefore skips downloading them and includes their existing Navidrome IDs when it creates or updates the playlist.
- **Manual saved jams:** the Save as permanent jam action now also creates or updates the corresponding playlist through the authenticated account's Subsonic API when Explo is configured for Subsonic/Navidrome. It matches existing songs by exact normalized title and artist, writes real Navidrome song IDs, and creates an empty playlist when the tracks have not been indexed yet so the next normal run can populate that same playlist. If an owned playlist with the same name already exists, it is updated rather than duplicated. Other users' playlists are never reused or modified.
- **Feedback:** the save confirmation reports how many tracks were added immediately and how many remain pending until their downloads are indexed by Navidrome.
- **Regression coverage:** tests cover same-title/same-artist matches with different album and duration, missing album/duration, case differences, high fuzzy thresholds, and rejection of a different artist. Backend tests cover exact title/artist-to-Navidrome-song-ID mapping and rejection of near matches.
- **Validation:** implementation is on feature/automatic-run-library-dedupe-and-subsonic-save. GitHub Actions and integrated image build must pass before publishing. Live ZimaOS/Navidrome/Navis verification is still required, including BLUE MOON by 9Lana, both curated and non-curated copies, and manual Save as permanent jam followed by an automatic run.


### Run-level library reuse, automatic Navidrome playlists and artist-credit integrity (2026-12-21)

- Automatic/manual run track matching now uses the authenticated Subsonic account's search3 results as the library permission boundary, consistent with the Navidrome playlist manager. Shared-library files visible to that account are eligible matches even when outside Explo's private download root; tenant-specific credentials and playlist ownership remain enforced.
- Already-present tracks remain in the run's track collection, are skipped by the downloader, and can be resolved to their existing Navidrome song IDs for playlist creation.
- Automatic playlist creation now follows manual-save semantics: include only tracks currently indexed/available in Navidrome and allow an empty playlist while all requested downloads are still pending. Missing tracks do not abort creation.
- Artist-credit parsing treats compact +81 as part of the artist name, while & separates the two primary collaborators in Aiobahn +81 & DEMONDICE. A MusicBrainz outage no longer collapses that credit into a synthetic combined artist or marks the track as a confirmed metadata-integrity error. Existing known single-artist names such as MYTH & ROID retain their whole-credit identity when MusicBrainz verifies them.
- Regression tests cover shared-library reuse, pending/available playlist track inclusion, empty automatic playlists, and the Aiobahn +81 / DEMONDICE artist-credit case.
- Existing stale catalogue relationships from previous scans may still need a library rescan; this change prevents the parser from recreating the incorrect split going forward. Verify that a rescan removes stale 81 and combined-credit artist rows before considering the catalogue cleanup complete.
- CI/runtime verification is pending.


## 2026-12-21 — Manual title variants, DEMON'S SHOT artist identities, and duplicate album reconciliation (in progress)

- Added a Music Management editor for manually entering a romanised title and/or translation, with preview, apply, accept, and restore. The original source-script title remains unchanged. The existing “Find verified romanisation” action is retained as an optional MusicBrainz suggestion; failure to find a provider result no longer prevents manual entry.
- **Still required before release:** make the accepted romanised title drive a safe, collision-checked filename rename in the same directory; keep the catalogue path, Navidrome indexing and rollback state consistent. The current editor writes the title-variant tags only and must not be described as filename-renaming complete.
- Added a specific verified catalogue interpretation for DEMON'S SHOT: `Aiobahn +81` and `DEMONDICE` are two primary artists. The compact `+81` suffix is never a collaboration delimiter and must never create an artist named `81`.
- Successful catalogue scans now remove artist identity rows that have no track, album, or artist-credit references. This cleans up stale zero-track/zero-album identities left by earlier incorrect scans without deleting any identity that still has catalogue relationships.
- Added a parser regression test for the exact DEMON'S SHOT credit. CI and a fresh ZimaOS catalogue scan are still required to verify the result against the existing library.
- The supplied manual-run log confirms duplicate skips are active for BLUE MOON, PSYCHO, AIZO and other existing tracks. The run matched 21 of 25 playlist tracks after the download/refresh stage and successfully created the Navidrome playlist. The four final unmatched tracks were `怪物` (YOASOBI), `アイ・アイ・ア` (Ado), `FREEDOM` (Ado), and `Value` (Ado); their download attempts failed with YouTube HTTP 403 responses. This is a provider download failure, not a playlist-creation failure.
- **New requirement:** extend the reviewed duplicate-identity reconciliation workflow from artists to albums. Album proposals must be based on strong identity evidence (matching MusicBrainz release ID where available, otherwise normalized title plus compatible album-artist identity), show affected tracks and paths, and reject conflicting release IDs or ambiguous ordered artist credits. Do not merge automatically.


### Follow-up requested 2026-12-21 — HTTP 403 retries and automatic romanisation

- Clarification: the `プロポーズ` path shown in the manual-run log was created after the user had purged `non-curated`; its presence does not establish that it was downloaded twice or that duplicate detection failed. Do not treat it as a duplicate regression without evidence of a pre-existing copy before that run.
- Added deferred YouTube HTTP 403 retry handling: first-attempt downloads across configured providers complete before retries begin; YouTube 403 failures are retried up to three times before audio processing and playlist creation, allowing recovered tracks to be included. Non-403 failures and non-YouTube provider errors are not retried by this path. Added classification tests.
- Added an automatic Japanese-to-Hepburn romanisation endpoint using the already-installed `pykakasi` runtime dependency. Its suggestion populates the same editable field as manual entry and title-suffix extraction; it is not treated as MusicBrainz-verified metadata.
- Added an optional checkbox in Library Integrity romanisation repair to also set the embedded `TITLE` tag to `{original title} - {romanisation}` in the same preview/apply transaction. It remains off by default. This changes the embedded title tag only; collision-checked filename renaming and catalogue/Navidrome path reconciliation remain outstanding.
- These additions are on PR #52 and require Go/frontend tests plus full integrated CI before merge or image publication.


### Completion pass 2026-12-21 — title rename and duplicate album reconciliation

- Implemented safe title-based filename rename when a romanisation proposal is accepted. It uses a no-overwrite hard-link/unlink operation in the same directory, retains the original extension, rejects collisions, and leaves the original filename untouched on failure. The proposal records the prior relative path; the acceptance handler updates the tenant catalogue relative path and SHA-256 path hash. Restore remains available before acceptance; accepted repairs are final, consistent with the existing repair lifecycle.
- Added duplicate album identity discovery and reviewed merge UI alongside duplicate artist reconciliation. The backend only allows matching normalized album titles and the same album-artist identity, blocks conflicting MusicBrainz release/release-group IDs, transfers track references and non-conflicting ordered album-artist credits, and deletes only the duplicate catalogue identity. Audio files and directories are never moved or deleted.
- Added authenticated catalogue routes and frontend API functions for album duplicate discovery and reconciliation.
- Existing deferred HTTP 403 retries, auto-romanisation and optional combined embedded title remain in the branch. Full CI is required to validate these combined changes before merge or image publication.


### Follow-up requested 2026-12-21 — romanised fallback album tags and folder integrity

- Added an optional checkbox to the Library Integrity romanisation repair for tracks whose embedded album name matches the track's original title (normalized for punctuation, spacing and Unicode compatibility). When selected, the reviewed proposal also changes the embedded `ALBUM` tag to the supplied romanisation. It is not shown for albums that appear to be genuine release names, and remains off by default.
- The checkbox is part of the same preview/apply/accept transaction as the title variants; it does not silently move files.
- **Folder integrity gap confirmed:** the current Library Integrity scanner does not compare the containing directory with the embedded album tag and does not move existing tracks. The download pipeline only creates the expected `non-curated/Artist/Album/Track` structure for newly downloaded tracks.
- **Required next implementation:** add a dedicated folder-integrity finding and explicit repair action. It must use the final embedded album tag, preserve the existing `curated/` or `non-curated/` root and artist folder, create the destination album directory when absent, refuse to overwrite a destination file, update the tenant catalogue relative path/path hash transactionally, and leave the original file in place if catalogue updates fail. Do not automatically move files during metadata preview or acceptance.
- Add regression tests for correct folders, missing album folders, mismatched album folders, curated/non-curated roots, collision handling, symlink/path traversal rejection, catalogue update failure, and preserving album/artist artwork sidecars.


### Folder integrity verification and catalogue consistency — 2026-12-21

- Corrected the earlier gap assessment: Explo already has a dedicated Folder Repair scan/apply workflow. It compares each catalogue-indexed track's containing artist/album folders with the embedded metadata as last indexed, plans safe moves, preserves the curated/non-curated partition and disc subfolders, creates missing destination directories, refuses destination collisions, rejects symlink traversal, and uses a recovery journal. Existing tests already cover album-folder mismatch, collision handling, symlink rejection, and interrupted move recovery.
- Closed the missing integration: successful folder moves now return the exact applied operations to the authenticated handler, which updates each track's relative path/path hash and the album directory path/path hash in a single tenant catalogue transaction. If the catalogue transaction cannot commit, the filesystem moves are rolled back using the folder-repair recovery logic rather than leaving the catalogue pointing at the old location.
- Folder repair reads album and artist names from the tenant catalogue, which is populated by the embedded tags during library scan. Accepting a romanised fallback album tag now immediately updates the linked catalogue album title/normalized title, so a subsequent Folder Repair scan targets the new romanised album folder instead of the stale pre-repair title.
- Accepted title, romanised-title and translated-title changes also refresh their corresponding track catalogue fields immediately.
- Added a regression assertion that folder apply returns the exact completed move operation needed for catalogue synchronization.
- Remaining validation: full Go tests, lint, frontend build, integrated release checks, and Docker image publication must all pass before this branch is merged or an image is announced.


## 2026-12-21 — Album Repair and Folder Integrity responsibility boundary

The implementation is deliberately split into two independently reviewable workflows:

- **Album Repair owns metadata only.** It reviews and writes embedded single/album tags and MusicBrainz release identity. It must not move, rename, create, or delete music files or directories.
- **Folder Integrity owns filesystem organisation only.** It derives expected paths from the already-updated embedded metadata/catalogue, previews moves, and performs collision-safe/recoverable moves while synchronising catalogue paths and hashes.
- The hand-off is metadata write → catalogue refresh/scan → Folder Integrity preview → explicit move apply → integrity rescan. Re-running Folder Integrity after a successful operation must be idempotent.
- Album Repair must retain tenant-scoped root validation, exact selected-track IDs, stale-file hash checks, verified backups, durable batch recovery state, and rollback on any failed tag write. Album verification must validate the actual MusicBrainz release metadata and compare the release's title, artist credit and track list; UUID syntax alone is not verification.
- Single candidates are independent of album verification. A single conversion writes ALBUM=Single, aligns album artist/primary album-artist credit to the track's primary artist, clears incompatible release identity, and preserves featured/contributor credits. Only explicitly selected tracks may change.
- Album verification applies reviewed album-level metadata to the selected album group while preserving track-specific tags and credits. Unverified or inconsistent group members must be visible before applying changes.
- The previous inferred romanisation checkbox that rewrote an album tag when it resembled a track title has been removed. Album romanisation remains a separate reviewed album-level operation.

**Current implementation status:** responsibility boundary agreed and the unsafe inferred romanisation-to-album-tag action removed from the track romanisation UI. The dedicated Album Repair queues, guarded metadata-only batch transaction, MusicBrainz release validation, and Folder Integrity hand-off remain in progress. No claim of end-to-end completion or runtime safety is made until automated tests and failure/recovery cases pass.


### Release review implementation — 2026-12-21 (in progress)

- Added tenant-local persistence for MusicBrainz release decisions (verified / rejected) through tenant schema migration 4. Decisions are keyed to the catalogue album and release UUID, so one user's review cannot affect another tenant.
- Added a release review endpoint that fetches the actual MusicBrainz release, including artist credits and recording track listings. The comparison checks the release title, album-artist credit, and every indexed local track title/artist credit before the server will accept a verified decision.
- Added a manual release UUID field and review panel in Album Repair. The panel displays release title, artist credit, date/status, release track count, per-track match results, and allows explicit confirmation or rejection. A rejected ID can be reconsidered for Single classification; a verified release remains protected.
- MusicBrainz lookup failures remain pending and are reported as inconclusive; they are not saved as rejections. A verification decision is rechecked server-side at save time.
- The release review is now wired into the existing Album Repair candidate queue. No audio files or folders are moved by this work.
- Still outstanding: add a grouped album metadata-consistency queue (normalized album title plus compatible album-artist identity), allow reviewing alternate releases for each group, and apply verified release metadata through the existing backup/recovery-backed metadata-only transaction. Add focused unit/integration tests for MusicBrainz response parsing, exact and conflicting track/artist matches, tenant persistence/isolation, rejected/verified state transitions, and provider outages. Full CI is currently running; this feature is not complete and PR #53 remains draft.


### Album metadata consistency queue and verified metadata preview — 2026-12-21 (in progress)

- Added a separate Album metadata review view. It groups catalogue album identities by normalized album title plus the internal album-artist identity (falling back to normalized album-artist credit when the catalogue artist identity is unavailable), and surfaces incomplete release ID, release-group ID, and MusicBrainz album-artist ID fields.
- The group view supports reviewing an existing release ID or manually entering an alternate MusicBrainz release UUID. It reuses the release review panel and tenant-persisted decision state.
- Release review now returns the actual MusicBrainz release track listing, release type, date/status, release and release-group IDs, album-artist ID, and per-local-track match evidence. Recording IDs are preferred; title plus compatible artist credit is the fallback. Verification is accepted only when the release title and album-artist credit match and every indexed local track is matched.
- After a release has been explicitly saved as verified, Album Repair can preview the verified album-level metadata for every indexed track and submit the non-empty proposals through the existing backup/recovery-backed metadata-only batch transaction. Tracks that already match all proposed tags are skipped; any other preview failure prevents the batch preview from being offered. This workflow does not move files or folders.
- Automated tests now cover MusicBrainz response parsing, release UUID validation, artist-credit join phrase preservation, recording-ID preference, and the title/artist fallback boundary.
- **Validation:** the corrected grouped-queue commit passed GitHub Actions run #1821. Newer commits add full release track-list rendering, verified-only metadata preview gating, and additional parser/matching tests; their complete CI run is still pending. PR #53 remains draft and must not be merged or published until the latest full CI passes and the recovery/isolation behavior has been reviewed.


### Release review hardening — 2026-12-21

- Release lookups now use the same process-wide MusicBrainz request pacing and retry implementation as the existing discovery lookups, avoiding independent rate-limiters competing for the provider.
- The review panel supports an explicit manual rejection even when MusicBrainz cannot return the release. A timeout, outage, or 404 does not itself mark the ID rejected; only the user's separate rejection action does.
- Verified album metadata preview now writes the release's date to the date tag and the release group's first-release date to originaldate when MusicBrainz supplies it. Missing optional MusicBrainz identifiers are omitted from the proposal instead of clearing existing values.
- The grouped queue flags missing catalogue release year and shows release year/original date separately.
- The latest full validation run for the code before this roadmap-only update is run #1838; the roadmap-only commit will trigger another run. No merge or image publication has been performed.


## Repair navigation reorganisation (2026-12-21)
- Added a dedicated top-level **Repair** navigation page immediately after **Find Tracks** and before **Settings**.
- Moved **Metadata Repair** out of the Find Tracks page and **Album Repair** out of Music Management; both are now sibling options within Repair.
- Music Management retains its library/catalogue and Playlist Management sections.
- Kept the existing repair workflows and their API/state handling intact; this change reorganises navigation and presentation only.
- Validation/build status: pending frontend lint/tests and a new image build.

## 2026-12-21 — Album Repair diagnostics and full catalogue reindex (implementation; CI/runtime validation pending)

- Album Repair's album-consistency and single-candidate handlers now write the underlying SQL query, row-scan and iteration errors to structured server logs with tenant/database context. The browser continues to receive a generic error, while operators can inspect the precise database failure without exposing SQL details to the client.
- Added MariaDB integration coverage that seeds a migrated tenant catalogue and verifies both Album Repair queues return the inserted album and track.
- Added a Settings → Database maintenance action for a complete per-tenant music catalogue rebuild. The action requires typing `REINDEX`, checks that the tenant music root is fully traversable and contains supported audio files, snapshots catalogue tables inside the tenant database, clears catalogue and catalogue-only data, and runs a fresh metadata scan against the audio files.
- On scan failure, the implementation attempts to restore the previous catalogue from the in-database snapshot and records the failed reindex. Backup tables are retained if recovery itself fails. Successful rebuilds remove the snapshots.
- The rebuild intentionally discards catalogue-only data that cannot be derived from embedded tags: Explo playlists/memberships, deleted-track history, MusicBrainz release verification decisions and manually maintained catalogue relationships. Curated state is recalculated from existing folder partition paths. Audio files, embedded tags, folders, personal configuration, user accounts and other tenants are not modified.
- Added MariaDB integration tests for a successful rebuild and restoration after an unreadable audio file.
- **Not yet release-ready:** the GitHub Actions run must pass Go lint, Go/MariaDB integration tests, frontend build, Docker build and ZimaOS Compose validation. The new integration tests require the CI MariaDB service; no runtime test against the user's library has been performed. The exact original Album Repair read failure is not yet known until the new structured error is captured from the affected deployment.
- Added a tenant-level maintenance lock that rejects concurrent catalogue mutations while a scan/reindex is running. Startup/request recovery detects incomplete reindex snapshots, restores the prior catalogue if the process stopped mid-rebuild, and removes stale snapshots after a completed or already-recovered operation. Recovery checks are cached per tenant for the lifetime of the manager.
- **Root cause found and fixed:** both Album Repair queue queries selected the latest verified MusicBrainz release ID with a scalar subquery that returned SQL NULL for ordinary unverified albums. Go attempted to scan that NULL into a non-nullable string, aborting row iteration and hiding the album groups. Both queries now COALESCE the absent ID to an empty string. The MariaDB queue integration test seeds an unverified album/track specifically to cover this path.

## 2026-12-21 — Album Repair usability and embedded artwork

- Made the Album Repair page-selection checkbox reversible. It now selects or deselects all eligible tracks on the current page while preserving any selections outside the page; verified releases and tracks with pending release IDs remain ineligible for Single classification.
- Added **Display Verified Releases**, unchecked by default. The candidate API excludes verified releases by default and includes them only when the explicit option is enabled. Verified rows remain protected from Single selection.
- Moved MusicBrainz release review details into an expandable row directly beneath the track being reviewed instead of appending the review panel at the bottom of the page.
- Added embedded/sidecar artwork previews to Album Repair candidate rows, local tracks in the release-review details, and metadata preview rows.
- Audited other song-list views: Music Search and Music Management catalogue track rows already display artwork; added artwork to metadata target and non-curated purge lists. Playlist Management now receives server-generated artwork URLs derived from tenant-relative paths in Navidrome's Subsonic response; raw filesystem paths remain private, and the artwork handler validates each request within the tenant music root. The recently deleted history stores only title/artist/timestamp and no longer has the source audio file, so embedded artwork cannot be recovered there.
- Added a MariaDB integration assertion that verified releases are hidden by default and appear only when `includeVerified=true` is requested.
- **Validation pending:** run Go lint/tests, frontend build, Docker build and ZimaOS Compose validation; then verify the visual behaviour in the isolated test image. No merge or production release yet.



### Follow-up requested 2026-12-21 — apply verified release artist IDs album-wide

- Release review now exposes every artist in MusicBrainz's ordered release artist-credit, including each artist name, MusicBrainz artist UUID and join phrase. Automatic album-artist ID resolution succeeds only when every credited artist has a valid UUID; it no longer silently takes only the first artist from a multi-artist credit.
- Verified album metadata preview automatically applies the complete ordered artist-ID set (semicolon-separated) to every matched local track in the reviewed album group through the existing backup/recovery-backed metadata-only transaction.
- Added a manual override field for one or more artist UUIDs. This is available when MusicBrainz omits an ID or the user needs to correct the artist identity. Every entered ID is UUID-validated before preview; an incomplete automatic ID set requires manual completion rather than silently writing a partial credit.
- The override affects only the album-artist MusicBrainz ID tag in the reviewed album preview; it does not rewrite track artist credits or catalogue artist relationships. Those remain separate metadata/identity operations.
- Added unit coverage for ordered multi-artist ID resolution, join-phrase/credit preservation, and rejecting incomplete or invalid automatic ID sets.
- **Validation status:** implementation committed to the existing draft PR branch. Go tests/lint, frontend build and complete CI have not yet been confirmed for these commits; runtime verification against a multi-artist release remains required. No merge or image publication.


## 2026-12-21 — Verified Singles folder hand-off (implementation; CI validation pending)

- Album Repair verification now persists the verified MusicBrainz release ID, release-group ID and primary release type (`Single`, `EP` or `Album`) directly on the tenant catalogue album record. Historical verified decisions are migrated from their saved evidence JSON; ambiguous albums with multiple conflicting verified release identities are deliberately not assigned a guessed classification.
- Added a tenant catalogue migration that gives albums a stable catalogue identity independent of their physical directory. Each catalogue album row receives an immutable album-ID-derived identity, independent of both its MusicBrainz release ID and physical directory. MusicBrainz IDs are used to find an existing album only when the match is unambiguous; duplicate/ambiguous release rows remain separate rather than being merged by guesswork. Physical `path_hash` is no longer unique, because several distinct single releases intentionally share one `Artist/Singles/` directory.
- Folder Integrity now identifies verified Singles from the first-class release type, which is populated by the migration for unambiguous historical verification evidence and updated atomically for new verification decisions. It plans moves directly into `curated/Artist/Singles/` or `non-curated/Artist/Singles/`; it does not create one folder per single release and does not infer Single status from an album title or generic `ALBUM=Single` tag.
- Each move remains a separately selectable, read-only-previewed Folder Integrity operation. The existing journal, source SHA-256 precondition, no-symlink/tenant-root path validation, rollback and catalogue transaction safeguards remain in force. The catalogue update targets the exact album ID belonging to the moved track so multiple releases sharing `Singles/` cannot overwrite one another's catalogue path.
- Filename collisions are handled without overwriting: a deterministic numeric suffix is selected (`Track.flac`, `Track (2).flac`, etc.). Existing files are retained. The plan explains when a suffix was needed.
- Re-scanning an already organised verified Single is idempotent. Non-verified tracks are not grouped as Singles. If a moved track must be re-probed and its embedded tags lack a release ID, the scanner retains the existing track-to-album catalogue identity instead of collapsing releases that share the Singles directory. Track metadata and embedded artwork are not rewritten by the move.
- Added Folder Integrity tests for verified Single routing, multiple same-name Singles, collision with a pre-existing destination, already-organised idempotency, and unverified-track exclusion. A MariaDB migration integration test recreates the pre-v5 schema and verifies that historical verified Singles are backfilled without merging separate catalogue rows that share a MusicBrainz release ID.
- **Validation pending:** the tenant migration, scanner SQL, Folder Integrity backend, frontend build and complete GitHub Actions suite must pass before publishing a test image. Runtime validation must confirm that a pre-existing verified release such as BALALAIKA is migrated, appears as a verified-Single move in Folder Integrity, and remains a distinct album after a subsequent catalogue scan. No merge or production publication.


## 2026-12-21 — MusicBrainz artist-credit join phrase matching

- Album release verification now compares the ordered underlying artist names rather than requiring identical display join phrases. For example, local `Aiobahn +81 & DEMONDICE` can match MusicBrainz `Aiobahn +81 feat. DEMONDICE`.
- A single artist name such as `MYTH & ROID` remains intact; the matcher does not split ampersands inside a one-artist name.
- Track title/artist fallback matching accepts equivalent join phrases while recording-ID matches continue to take precedence.
- Added regression tests for join phrase differences, artist order, single artist names containing ampersands, and the DEMON'S SHOT case.


## 2026-12-21 — Release-ID verification, per-track diagnostics and Navidrome artwork fallback

- Release review remains **Release ID only**. It fetches the MusicBrainz release and track listing; no recording ID lookup or URL parsing is required from the user.
- Track matching checks the existing MusicBrainz recording ID first. If it does not identify a unique release track, fallback uses the explicit `ORIGINALTITLE` value when present; otherwise it removes a romanised suffix only when that suffix exactly matches the separately stored romanised title. It never guesses which part of an arbitrary hyphenated title is original.
- Text fallback requires compatible artist credit. Known disc/track position must corroborate the match; duplicate title/artist candidates remain unresolved unless position uniquely identifies one. Ambiguous or unmatched tracks are never assigned guessed IDs.
- Album title and album-artist differences are now treated as repair proposals rather than blockers, provided every local track has a unique match. The preview includes album/release IDs, release-group ID, release type/status/date, per-track recording and release-track IDs, verified track artist credit and complete ordered artist IDs where MusicBrainz supplies them.
- Track artist credits are never replaced with the release-level album credit when MusicBrainz omits a recording-level credit. Missing track artist data is reported and the existing track artist fields are preserved.
- Verification requires an indexed SHA-256 snapshot for every local track. The metadata preview sends that exact snapshot to the server; a file that changed since release review is rejected before a proposal is created. Existing backup, hash-precondition, apply/restore and explicit-acceptance safeguards remain in force. Actual audio-tag changes still require preview, explicit apply, and Keep changes; release verification itself does not write tags.
- Added tenant catalogue migration 6 for explicit original-title storage and complete ordered track artist-ID lists. The scanner preserves the original title and full artist-ID list while keeping the legacy single-ID column UUID-safe.
- All release lookup errors, track match outcomes, missing artist-credit/ID warnings, file-hash warnings and per-track preview/recovery failures are attached to the corresponding song's collapsible diagnostics instead of being appended to the page-level error block. Page-level errors remain for failures with no track association.
- Playlist Management now uses the tenant-validated local artwork route first and carries a fallback URL for Navidrome's opaque `coverArt` ID. If local embedded/sidecar artwork is missing, the UI retries through an authenticated server-side Subsonic `getCoverArt` proxy. Playlist entries and library-search results use the same fallback; the browser receives neither Navidrome credentials nor raw server filesystem paths.
- Added tests for original-title and position-aware matching, ambiguous matches, ordered artist IDs, stale file-hash rejection, authenticated cover-art retrieval, and local-to-Navidrome playlist artwork fallback.
- **Validation status:** draft PR #53 passed Build and Test on commit `aed245d`: Go/MariaDB tests, Go lint, frontend build, Docker build and ZimaOS Compose validation all succeeded. The separate `Latest Release` workflow is publishing the `album-repair-test` development image; no production `latest` tag, release, merge or automatic ZimaOS deployment is involved. Runtime verification against the actual tenant library and Navidrome account remains outstanding.


### Follow-up — MusicBrainz release-type lookup fix (2026-12-21)

- Root cause of releases such as 9Lana's **BLUE MOON** showing “Not specified by MusicBrainz”: the release lookup parsed `release-group.primary-type` and `secondary-types`, but its MusicBrainz API request did not include `release-groups`. The API could therefore return release details and recordings without the classification object used by the review UI.
- Added the `release-groups` include to the release lookup request. This allows the existing review parser to receive the primary type (Single / EP / Album) and secondary types.
- Added a regression test asserting the release lookup requests release-group data.
- No local music metadata, files or folders are changed by this fix.
- CI for the follow-up commits is pending; do not treat the test image as updated until the new workflow passes and publication completes.

## 2026-12-21 — Verified release persistence and reindex reconciliation (implementation in progress)

- Added tenant migration 000008 with a durable `music_verified_album_releases` ledger that has no foreign key to rebuildable album rows. It imports historical `decision='verified'` records and retains the complete prior review evidence, including matched track paths, SHA-256 snapshots, recording IDs, release-track IDs and ordered artist credits.
- New explicit release confirmations write the durable ledger in the same tenant database transaction as the existing verification decision and catalogue identity update. Reconfirming the same source album/release updates the ledger entry rather than duplicating it.
- Reindex now reads the durable ledger after the new catalogue scan and attempts exact reattachment using every reviewed track's relative path and SHA-256. A release is reattached only when the complete reviewed set resolves to one rebuilt album and existing recording IDs do not conflict. It restores the album release identity/type and recording IDs, recreates the current verification row using the rebuilt catalogue IDs, and refreshes the evidence snapshot.
- Unmatched, incomplete or conflicting historical evidence is retained in the durable ledger and logged for a dedicated repair workflow; it is not guessed from album names.
- **Not complete yet:** restore all ordered artist-credit relationships from the evidence; imprint release/recording/release-track/artist IDs and verified provenance into format-appropriate embedded tags at confirmation; add the user-facing Verified Metadata Repair queue to find older verified releases and safely apply missing/outdated tags; add migration/reindex/reconciliation integration tests and metadata round-trip tests; validate the migration and reindex against MariaDB and run full CI. The current implementation is a persistence foundation, not a finished user-facing feature. Do not treat it as release-ready or run a production reindex based on this work yet.

### Follow-up implementation progress — 2026-12-21

- Reconciliation now runs after every successful catalogue scan, not only full reindex. This prevents a routine scan from dropping an explicit verified decision that was restored from the durable ledger.
- Reindex/scan reconciliation restores complete ordered album and track artist relationships when every artist in the saved MusicBrainz credit has a valid MBID. It preserves the exact display credit string and join phrases; incomplete ID sets are not split or guessed.
- Added structured `musicbrainz_release_track_id` storage (tenant migration 000009), and the scanner now reads the embedded release-track ID separately from the recording ID. Reconciliation restores both identities independently.
- Added a stable evidence digest based on MusicBrainz evidence/match decisions, deliberately excluding local file paths, catalogue IDs and whole-file hashes. This allows metadata remuxing to change a file hash without invalidating the evidence digest.
- Confirming a release now automatically prepares and applies the metadata imprint from the exact approved MusicBrainz evidence. The applied files retain rollback backups and the UI presents the exact changes for a Keep/Restore decision; an incomplete preview or failed read-back never replaces the originals.
- Added read-back verification for identity, artist-credit, release and Explo provenance tags before an audio file can be atomically replaced. Unsupported/lost tags therefore fail while the original file remains intact.
- Added a post-apply snapshot reconciliation endpoint. After the user chooses Keep or Restore, the current whole-file hashes are recorded back into the durable evidence so the next scan/reindex can safely match the now-imprinted or restored files.
- Added a dedicated **Verified metadata repair** queue. It lists verified releases separately, and opening a release review fetches current MusicBrainz evidence again; the existing full-album metadata preview then proposes only missing/outdated values.
- Added integration assertions for migration versions 8 and 9, the durable verification ledger, and the release-track identity column, plus a unit test proving the evidence digest is stable across local file snapshot changes.

- **Still pending validation:** latest CI after the most recent changes; MariaDB-backed test of importing legacy verified decisions into migration 000008; end-to-end reindex/normal-scan tests with multiple artist credits and post-imprint file hashes; runtime metadata round-trip coverage across MP3, FLAC, OGG/Opus and APE; and manual UI validation of the Verified metadata repair queue. No production image has been published and no production library has been modified.


- Follow-up UI behavior: release confirmation automatically applies the reviewed metadata proposals with backups, then requires Keep or Restore. The durable file snapshots are refreshed after either choice, so an intentional restore also leaves the verification evidence aligned with the restored originals.


- Added a ledger-backed Verified Metadata Repair queue endpoint. It reconstructs candidates from saved evidence even when a reindex could not reattach the current verification row. It resolves old relative paths against current tenant tracks and hashes the live files; unchanged snapshots remain verified, changed snapshots require a fresh live MusicBrainz review and explicit reconfirmation, and missing/split paths are shown as unresolved instead of guessed.


- Added migration 000010 to distinguish active verified ledger entries from explicitly rejected historical entries. Re-verifying a different release for an album supersedes the prior active decision; rejecting a release updates the durable ledger too, so rejected records are not resurrected by reindex or shown in the repair queue.
- Verification confirmation now re-hashes the actual on-disk files (not only the last catalogue snapshot) before accepting the decision. After Keep/Restore, the snapshot endpoint updates the current track hash and deliberately invalidates the scanner size fast path so the next scan must re-read the written tags.


- Strengthened the file-write safeguard: before replacing an audio file, metadata repair now compares FFprobe SHA-256 hashes for every audio packet in the original and remuxed output. The original remains in place if any audio packet changes or cannot be verified. Local packet-hash round-trip checks passed for MP3, FLAC, Opus and Vorbis/Ogg; APE still needs a fixture-based runtime check.


- Manual album-artist UUID overrides entered during release verification are now included in the durable evidence in MusicBrainz credit order. The repair flow requires one unique valid UUID per album-artist credit, preventing a manually resolved multi-artist relationship from being lost during later reindex.


- Added migration 000011 to backfill every older verified database decision, including records with missing or malformed review JSON. These are retained as unresolved repair-queue entries rather than being silently lost when the old verification table is later rebuilt.


- Metadata read-back now checks both container-level and stream-level tags. This is required for Ogg/Vorbis and Opus, where FFprobe exposes tags under `streams[].tags` rather than `format.tags`; a dedicated stream-tag test was added.


- Reindex reconciliation now also finds imprinted tracks after Folder Integrity moves or renames them: it prefers the unique MusicBrainz release-track ID, then a unique recording ID, and only then the prior relative path. A moved track is reattached automatically only when the reviewed whole-file hash and identities still match; otherwise it is routed to revalidation.


- The ledger-backed repair queue uses the same identity fallback as reindex when old paths have moved: a unique release-track ID, then a recording ID only when it is unique in the current library. Ambiguous identities remain unresolved.

## 2026-12-22 — Verified-release persistence, metadata imprint and legacy repair (implementation in progress)

The three requested parts are being implemented as one workflow:

1. **Durable verification and reindex**
   - Tenant migration 000008 stores explicit verified-release evidence independently of rebuildable catalogue album rows. Migrations 000010–000011 retain rejected decisions and backfill malformed/empty legacy evidence as unresolved records instead of dropping it.
   - Reindex preserves this ledger, maps reviewed tracks using release-track/recording IDs before exact paths, and reattaches album identity, ordered artist credits, recording IDs and release-track IDs only when the complete current track set, snapshots and identities remain consistent.
   - Changed snapshots or identity conflicts remain discoverable for revalidation; multiple conflicting verified releases are not automatically selected.

2. **Metadata imprint after explicit verification**
   - Album Repair prepares metadata-only proposals for every uniquely matched track after the user confirms the release. Proposals include release ID, release-group ID, recording ID, release-track ID, ordered artist IDs/credits, album-artist IDs/credits, release type/status/date and Explo verification provenance/evidence hash where available.
   - The existing backup-backed apply/keep/restore process is used. After keep or restore, the durable evidence file snapshots are refreshed; a failed refresh blocks reindex until retried.
   - Format-specific tag mappings and read-back requirements exist for MP3, FLAC, Opus, Ogg and APE/WavPack/ Musepack families. Added mapping coverage for the verified-release field set.

3. **Verified Metadata Repair and legacy reconciliation**
   - Album Repair includes a Verified Metadata Repair queue built from the durable ledger, including records that were not reattached by reindex.
   - Records with valid historical track evidence can be mapped to current files and flagged verified or needing revalidation. Changed files require a fresh live MusicBrainz review before any new imprint.
   - Older records without usable per-track evidence now offer possible current album candidates only when normalized album title and ordered artist-credit text match exactly. These are explicitly unresolved manual-review candidates; the candidate is not linked or approved automatically. The user must fetch current MusicBrainz evidence, match every current track and explicitly confirm again. Records with no safe candidate remain visible as unresolved.

**Automated validation status:** an earlier Go test run exposed an outdated integration assertion that expected only the well-formed legacy record, despite the new migration intentionally retaining malformed historical records too. The assertion was corrected and expanded to cover both a manual re-review candidate and an unresolved fallback, and metadata tag mapping tests were added. Latest CI for commit `2ddd2b5d0ccb96cc4cc044761062912f1fefb059` is pending.

**Still required before release:** confirm the latest Go test run; add/complete MariaDB integration coverage for successful full reindex restoration, changed-file revalidation, conflicting releases, legacy manual re-review, and failed reindex rollback; verify actual FFmpeg tag round-trips (including multi-artist ordered IDs) for each supported container; ensure all partial failures restore or retain recoverable backups; and perform runtime testing in the ZimaOS test deployment. No production image or deployment is authorized by this work.

### Additional safeguards and metadata completeness (2026-12-22)

- Reindex snapshots now include the durable verification ledger even though it is not cleared. This matters because the reconciliation pass refreshes ledger evidence with rebuilt track IDs and paths; if a later step fails, rollback restores the ledger alongside the old catalogue.
- Reindex writes a durable running-scan marker before the destructive catalogue reset and re-inserts the same scan ID inside the reset transaction. Interrupted reindex recovery can therefore distinguish a running rebuild from a completed one. Legacy backup sets created before the ledger snapshot was introduced remain recoverable.
- A missing recording/release-track tag is no longer treated as a conflict when the durable verified evidence supplies that identity. Reindex may restore that missing ID after the track has been matched by the stored release-track/recording identity or exact path and SHA-256 snapshot. A different non-empty identity remains a hard conflict.
- Verified album artist IDs are now imprinted as an ordered semicolon-separated MusicBrainz Album Artist Id list, not just the first artist. The scanner reads the list and rebuilds the ordered album-artist relationships. Duplicate writes to the same underlying tag are avoided.
- If an explicit fresh review finds all verified tags already correct, the repair workflow still refreshes the durable whole-file snapshots. This handles older files that already contain some or all of the desired tags without leaving the ledger stale.
- Added a MariaDB integration test for restoring a verified release, release-group/type, recording and release-track IDs, and ordered album/track artist relationships across full reindex. Added rollback coverage asserting the durable ledger is restored after a failed reindex.
- The latest completed Go run still needs to confirm the new integration coverage and the subsequent mapping fixes. No release-ready claim is made until CI passes.


## 2026-12-22 — Reviewed-track path diagnostic test image

- The reviewed-track verification path now emits a safe resolver category (invalid_relative_path, path_traversal, tenant_root_resolution, tenant_path_resolution, symlink_escape, or missing_tenant_parent) alongside album/track IDs and boolean path/root shape indicators. Absolute host paths and raw OS error strings are intentionally excluded from logs.
- The user-facing conflict response and verification safeguards are unchanged. The diagnostic build does not rewrite legacy paths, bypass containment checks, or relax file/hash validation.
- Unit coverage asserts the expected categories for scanner-style paths, absolute paths, traversal, symlink escape and missing roots, including that public errors do not leak filesystem paths.
- Next runtime step: deploy the diagnostic test image, reproduce one failed release confirmation, and inspect the corresponding structured warning. The category will distinguish malformed/legacy stored paths from tenant-root or live filesystem resolution failures. No path repair should be automated until the observed category and exact safe mapping are established.
- The branch's Latest Release workflow publishes this branch as ghcr.io/t9511891-star/explo:album-repair-test; this is the intended diagnostic test tag, not the integrated production tag.


## 2026-12-22 — Root cause found: release evidence hashing erased reviewed track identity

- Runtime diagnostics showed every rejected confirmation had `track_id=0`, `relative_path_empty=true`, and `invalid_relative_path`. The tenant-root resolver was correctly rejecting an empty path; this was not a mount, symlink, or legacy-path problem.
- Root cause: `albumReleaseEvidenceHash` accepted the review by value but then cleared local-only fields on `review.Tracks`. A Go slice is a descriptor over a shared backing array, so this mutated the caller's authoritative review too. The review endpoint then persisted the already-cleared track IDs and relative paths in the server-side review session. Confirmation consequently received zero IDs and empty paths for every track.
- Fix: clone the track slice inside `albumReleaseEvidenceHash` before clearing local-only fields for the evidence hash. The immutable hash still excludes local path/ID/hash fields, but the caller's review remains intact for persistence and confirmation.
- Regression coverage now asserts that calculating the evidence hash does not mutate the caller's track ID or relative path, while the existing hash-stability checks remain.
- Commits: fix `1462e6d`; regression test `00ed121`.
- **Runtime status:** code fix is committed; CI and a new diagnostic image must pass before asking the user to update the test container. After deployment, retry one review/confirmation. The expected result is that diagnostics no longer show empty paths or zero track IDs; all existing path containment, file hash, and catalogue snapshot safeguards remain enabled.


## 2026-12-22 — Single-release imprint and Album Repair review UX

- Verified MusicBrainz releases whose primary type is `Single` now propose an empty `ALBUM` tag instead of copying the release title (often the song title) into the album field. MusicBrainz release, release-group, recording and release-track IDs remain intact; `ALBUMARTIST` and the explicit single classification are still imprinted.
- Verified-release metadata previews and Keep/Restore controls now render inside the expanded MusicBrainz release-review panel rather than in a detached section at the bottom of Album Repair.
- A unique original-title + compatible artist-credit match is now sufficient even when the local disc/track number is stale. Position remains required to disambiguate multiple same-title/same-artist release candidates. This addresses false negatives caused by stale local numbering without relaxing ambiguous-match safeguards.
- Local disc/track position is now visible in the review row to make remaining unmatched cases diagnosable.
- Avoided refreshing the verified-repair queue immediately after metadata files are changed but before the user chooses Keep/Restore. That refresh compared new file bytes with the old durable snapshot and temporarily mislabeled the pending imprint as needing revalidation. The queue is refreshed after finalization and durable snapshot sync; no-op imprints refresh after their immediate sync.
- Regression tests updated for unique title/artist matching with stale local position. CI must pass before publishing the next test image.

### 2026-12-23 — Standalone single verified-state UI and evidence sync follow-up

- A track-scoped verified ledger entry is now shown as **Verified release** ahead of the generic standalone-single review label; the status no longer incorrectly suggests that a successfully confirmed single remains pending.
- Finalizing metadata imprint now refreshes durable SHA-256 snapshots for track-scoped reviews as well as album-scoped reviews. The retry action also passes the track ID and track-scoped flag when no catalogue album exists.
- This closes a UI/snapshot-sync gap found during live acceptance testing. Automated validation and a fresh test-image publication are still required. No catalogue reindex should be run until the standalone-single lifecycle is confirmed end-to-end.


## 2026-12-23 — Navidrome verified-Singles collection grouping (approved; implementation in progress)

The user approved implementing a unified Navidrome Singles collection per primary artist. This is a separate follow-up to the current PR #53 verification-reliability work. Keep PR #53 open and do not weaken its verification or file-integrity safeguards.

### Approved behavior

1. **Stable artist-scoped collection identity:** every explicitly verified MusicBrainz Single receives a stable `EXPLO_SINGLE_COLLECTION_ID` shared by that primary artist's verified Singles. Prefer the primary artist's MusicBrainz artist UUID as the identity basis; use a deterministic persisted fallback when no UUID exists. Do not derive identity solely from the display name, because artist renames must not split a collection.
2. **Consistent Navidrome display tags:** write `ALBUM=Singles - <Primary Artist>` and `ALBUMARTIST=<Primary Artist>`. For a multi-artist track, `ARTIST` retains the complete ordered artist credit. Example: `ALBUM=Singles - Aiobahn +81`, `ALBUMARTIST=Aiobahn +81`, while `ARTIST` retains `Aiobahn +81; DEMONDICE` (with the original ordered credit/join phrase preserved by the existing Explo evidence/catalogue model).
3. **Preserve real MusicBrainz identities:** the collection ID is an additional grouping key, never a replacement for `MUSICBRAINZ_ALBUMID`, recording ID, release-track ID, release-group ID, or verified artist-credit evidence. Keep each track's actual release identity and Explo's durable verified-release ledger intact; do not create synthetic catalogue albums just to obtain a Navidrome grouping.
4. **Navidrome PID configuration support and documentation:** document/provide the matching custom-tag configuration. Navidrome must import the custom tag as an album-level tag and evaluate it before MusicBrainz album ID for the Album PID, then fall back to MusicBrainz album ID and the ordinary album metadata composite. Candidate 0.61.2-compatible form to validate against the installed version:

   ```toml
   [Tags.explo_single_collection_id]
   Aliases = ["EXPLO_SINGLE_COLLECTION_ID"]
   Album = true

   [PID]
   Album = "explo_single_collection_id|musicbrainz_albumid|albumartistid,album,albumversion,releasedate"
   ```

   The custom tag's declared normalized name (not its alias) is used in the PID expression. Validate this against Navidrome 0.61.2 before calling the configuration verified. Navidrome requires a full library scan after custom-tag/PID changes.
5. **Legacy verified-Single migration:** offer a safe, explicit repair path for already verified Singles from older Explo versions. Build candidates from durable verification evidence, require unique track/file identity and current SHA-256 consistency, preview the exact proposed tag changes, and use the existing Keep/Restore workflow. Never bulk-tag unverified or ambiguous tracks and never silently advance a changed snapshot.
6. **Keep Folder Integrity separate:** Explo's metadata imprint establishes the Navidrome album grouping; Folder Integrity remains responsible for physical placement under the artist's `Singles/` folder. Do not move files as a side effect of metadata tagging or verification.
7. **Regression and runtime validation:** cover single-artist collections, multi-artist singles assigned to only the primary artist's collection, different release IDs grouped into one artist collection without losing their individual identities, ordinary album grouping unchanged, stable identity across artist display-name changes, legacy repair, full scan/reindex reconciliation, and metadata read-back/audio-integrity checks across supported formats. Verify that a full Navidrome scan groups all verified Singles by primary artist while ordinary albums remain separated by their MusicBrainz release IDs.

### Non-negotiable safeguards

- This feature is opt-in/configuration-dependent until the user's Navidrome instance has the custom tag and PID configuration.
- Never overwrite the original release/recording/release-track IDs with the collection identifier.
- Never split a single primary artist name such as `Aiobahn +81` or `MYTH & ROID`; never promote a featured/secondary artist into the Singles collection owner.
- No catalogue reindex is part of rollout. The existing user constraint remains: do not reindex until all verification problems are fixed and validated.
- No production deployment or automatic changes to the user's Navidrome configuration are authorized by this roadmap item.

**Status:** implementation is on `feature/navidrome-singles-collection` in draft PR #54. Core metadata imprint, track-scoped legacy repair, standalone Singles indexing, reindex identity restoration, and Folder Integrity support are implemented. CI run #51366904154 passed Go tests, Go lint, Docker build, and ZimaOS multi-user Compose validation. Navidrome 0.61.2 end-to-end grouping still requires runtime validation. The existing PR #53 test image remains a separate artifact.


## 2026-12-23 — Navidrome Singles implementation started

- Added the `EXPLO_SINGLE_COLLECTION_ID` custom metadata field to the existing metadata-repair preview/read-back pipeline.
- Release reviews now expose each track's catalogue primary artist and a stable artist-scoped collection identity. Verified single metadata previews use `ALBUM=Singles - <Primary Artist>` and `ALBUMARTIST=<Primary Artist>`, while retaining the complete track artist credit and the original MusicBrainz release/recording/release-track identities.
- Standalone verification and the verified-metadata Keep path recheck and persist fallback collection identities before finalizing the imprint.
- The verified-release review restores previously confirmed artist IDs for legacy track-scoped and album-scoped Singles. Album-scoped evidence is reused only when the current track matches the saved path plus a stable SHA-256, MusicBrainz recording ID, or MusicBrainz release-track ID. Existing collection tags are read from ffprobe metadata and preserved on re-review.
- The verified-release queue now has a page-level legacy repair action: it re-reviews all verified rows on the page, builds every eligible Single metadata preview first, and applies the combined proposals as one rollback-protected batch. Any ambiguous, stale, or failed preview aborts the batch before file changes; Keep/Restore then refreshes evidence snapshots for every release.
- Catalogue scans rebuild the artist-to-collection map only from files carrying the Explo verification flag, the MusicBrainz release-review method, a Single release type, and a valid release ID. The map is included in reindex reset and rollback snapshots so it can be rebuilt from embedded tags after a reindex.
- Verified Singles with a valid collection tag remain standalone in Explo (`music_tracks.album_id` is left unset); their `ALBUM=Singles - <Primary Artist>` tag is for Navidrome's file-tag grouping, not a synthetic Explo catalogue album. The track-level MusicBrainz release ID remains stored on the track.
- Folder Integrity now includes album-less tracks and identifies verified Singles through track-scoped verified release evidence. It can move a verified Single directly from the artist root or an old album directory into `curated/<Primary Artist>/Singles/` or `non-curated/<Primary Artist>/Singles/` without requiring an Explo album association.
- Automated checks and end-to-end Navidrome 0.61.2 grouping validation are still pending. No production scan, reindex, or deployment is part of this change.


## 2026-12-23 — In-app Settings Guides

**Implementation added to the Navidrome Singles collection branch; automated validation pending.**

- Added a Guides subsection inside the Settings page so users can find operational setup instructions in the app rather than relying on external notes.
- Added the Navidrome verified-Singles guide with the complete `navidrome.toml` snippet, copy action, host/container path explanation, restart and full-scan steps, and explanation of the Explo custom collection ID.
- The guide distinguishes a Navidrome library scan from Explo's destructive catalogue reindex and explicitly warns users not to reindex merely to apply the Navidrome configuration.
- Future guides should cover other integrations and workflows that require external configuration, explain why each step matters, and be kept in sync with supported app behaviour.


## 2026-12-23 — Expand Guides into an operational user handbook

**Implemented on the Navidrome Singles branch; automated validation pending.**

- Guides is a first-class subsection inside Settings, intended to document user-visible workflows and dependencies that require action outside Explo.
- Added separate guides for YouTube/YouTube Music downloading, Soulseek via Slskd, and Lidarr, including external prerequisites, API credentials, container volume/path sharing, what each provider is suited for, provider fallback order, and operational trade-offs.
- Added manual-run guidance for Normal versus Skip mode, playlist selection, output monitoring, stop behaviour, library matching, and playlist replacement.
- Added automatic scheduling guidance covering per-playlist schedules, day/time setup, the need for Explo to remain running, and when manual runs are preferable.
- Added discovery-source guidance distinguishing ListenBrainz from authenticated YouTube Music recommendations and explicitly separating discovery configuration from download-provider configuration.
- Navidrome Singles guide remains available with its complete TOML configuration, copy action, host/container path, restart/full-scan instructions, and warning not to run an Explo catalogue reindex for a Navidrome configuration change.
- Ongoing policy: every feature with an external prerequisite, setup step, recurring workflow, data/library consequence, or important limitation must have a user-facing guide. Keep guides aligned with actual implementation and clearly mark optional integrations versus required setup.

- Added a general external-service and storage guide covering media-server reachability/authentication, ListenBrainz tokens, YouTube Music browser authentication (distinct from downloader credentials), Docker shared-volume requirements, and a troubleshooting order for external connections.


## 2026-12-23 — Preserve Album Repair list position after Keep/Restore

**Implemented as a UI-only change on `feature/navidrome-singles-collection`.**

- Post-finalization refreshes for Keep changes and Restore changes now update the existing Album Repair rows/groups in place without replacing the list with a loading placeholder.
- Stable row keys keep the current list mounted, preserving the user's scroll position, active queue, page, search filter, and current selection while refreshed data is applied.
- Refresh failures retain the currently displayed list and report the error instead of clearing the UI state.
- No verification decisions, MusicBrainz matching, file hashing, metadata preview/apply, rollback, snapshot synchronization, or file/folder operations were changed.
- Validation still required through frontend/build CI; this is intentionally limited to refresh/render behaviour.


## 2026-12-23 — Show metadata-tag verification date in Album Repair

- Added a Last verified line beneath Partition / Path in the Album Repair track queues.
- The displayed date is read from the audio file's `EXPLO_VERIFIED_AT` metadata tag, not inferred from the database ledger timestamp.
- Tracks with no Explo verification tags display **Never**; a verified flag without a date displays **Date missing**; files whose tags cannot safely be read display **Unavailable** rather than incorrectly claiming they were never verified.
- The backend reads only the current page's files, validates each path against the tenant music root, rejects symlinks/non-regular files, and limits concurrent ffprobe reads. No audio files or metadata are modified.


## 2026-12-24 — MusicBrainz request-amplification safeguards (PR #56)

- Reduced automatic transient-error retries to one retry (two total attempts) and applied conservative status-specific backoff: 30 seconds for HTTP 429, 15 seconds for 503, and 5 seconds for 502/504, always honoring a longer Retry-After.
- Added a process-wide circuit-breaker cooldown after exhausted transient failures. During the cooldown, successful cached responses remain usable but new outbound lookups fail fast with a clear retry-after message instead of adding more pressure to MusicBrainz.
- Bounded artist-credit segmentation to six source segments and 24 distinct candidate lookups. Over-limit credits are rejected before any provider request; common multi-artist credits and the Aiobahn +81 / MYTH & ROID safeguards remain supported.
- Fixed cache expiry bookkeeping so an expired key cannot remain in the FIFO order and prematurely evict a refreshed cache entry.
- Added regression coverage for bounded artist-credit requests, retry/backoff policy, and provider-status classification. All changes remain read-only with respect to the music catalogue and audio files.


## 2026-12-24 — Album snapshot eligibility and verified Single auto-refresh

**Fix in progress on `fix/album-snapshot-and-single-refresh`; validation required before publication.**

- Album release review now counts a track as having a stable snapshot only when the live file hash was successfully checked against the catalogue hash. A non-empty but stale catalogue hash can no longer make an Album appear eligible and then fail at confirmation.
- Added regression coverage for matched Album tracks where one live snapshot is stale: the track remains matched, but the release is not eligible.
- Verified Single metadata preview no longer requires a complete release-level album-artist ID set. A Single uses its track's primary artist and stable Singles collection identity; missing release-level IDs must not block writing `Singles - Artistname` or the post-imprint evidence refresh. Album/EP reviews retain the strict complete ordered-ID validation.
- No existing verification decisions, catalogue rows, files, or tags were changed by this patch. No catalogue scan, reindex, or deployment was run.


## 2026-12-24 — Outstanding Album Repair refresh and legacy-Single snapshot defects

**Observed during runtime testing; investigation and fixes required. These are separate from the earlier Keep/Restore list-refresh improvement and must be validated against the actual verification lifecycle.**

### Verified entries do not leave the outstanding list immediately

- After a release is verified, its row remains in the Album Repair list until the user manually refreshes the page.
- The row also fails to display the green **Verified** status immediately, despite the verification having completed.
- Expected behaviour: once verification and its metadata/evidence finalization succeed, refresh the affected row/group in place from the authoritative server response. The row must show the green **Verified** indicator and be removed from any outstanding/unverified queue immediately, without a full page reload. Preserve list position and unrelated selections where possible.
- Trace the full post-confirmation path (verification result, metadata preview, Keep/Restore if applicable, evidence snapshot synchronization, queue reload/state update). Do not optimistically mark a track verified or remove it before the server confirms the durable verification decision and required snapshot synchronization. On partial failure, keep an accurate pending/error state and allow retry.
- Add regression coverage for Single and Album/EP verification, including the no-metadata-change path and the Keep path. Assert that the UI updates without browser refresh, the green status is correct, and the verified item no longer appears in outstanding results. Also assert failed evidence synchronization does not falsely mark the item complete.

### Legacy verified Singles report live SHA-256 mismatch

- During **Scan Album Repair**, multiple legacy Single tracks report: `This legacy single is safely mapped, but its live SHA-256 differs from the saved verification snapshot. Open a fresh MusicBrainz review before re-imprinting metadata.`
- These entries are already mapped to a unique current file, but the live file hash differs from the saved verification snapshot. The warning currently directs the user to a fresh MusicBrainz review; determine why these legacy files have diverged and whether the difference is an expected prior Explo metadata imprint, a previous Keep/Restore snapshot that was not synchronized, a path/evidence reconciliation issue, or a genuine later file modification.
- Compare durable ledger evidence, saved review snapshot, catalogue hash, current live SHA-256, current path, track/release/recording/release-track IDs, and embedded Explo/MusicBrainz tags. Identify the first point at which the hashes diverge. Do not assume that a unique identity match proves the audio file is unchanged.
- Provide a safe legacy reconciliation path only when the evidence establishes that the difference is an expected metadata-only transition and audio integrity can be independently verified. Otherwise retain **Needs revalidation** and require a fresh MusicBrainz review. Never silently replace the saved SHA-256, auto-approve a changed file, or weaken path containment, symlink rejection, unique identity matching, and snapshot checks.
- Add regression cases for (a) legacy verified Single with an expected metadata-only hash change and independently unchanged audio, (b) genuine audio/content modification, (c) tag-only modification, (d) moved but uniquely identifiable file, and (e) ambiguous/duplicate identity. Only the safely reconciled metadata-only case may recover without a fresh review.

**Priority:** blocking for reliable Album Repair acceptance. Do not run a catalogue reindex as a workaround; preserve the current catalogue and files while diagnosing both issues.


## 2026-12-24 — Runtime acceptance: MusicBrainz release review and request pacing

**User-confirmed working behaviour.** Release review can now be considered fully working for normal use:

- The user has performed release reviews without encountering a single HTTP 503 since the shared MusicBrainz pacing/cache safeguards were introduced.
- The resulting wait is approximately five seconds, which the user explicitly considers acceptable.
- Treat the current request pacing, caching, and retry behaviour as accepted; do not optimize away the protective delay merely to make reviews faster.
- No further release-review reliability work is currently required based on this runtime feedback. Keep the existing throttling protections in place while addressing the separate Album Repair queue-refresh and legacy-Single snapshot defects below.

This acceptance applies to MusicBrainz release lookup/review itself. It does **not** close the outstanding post-verification UI refresh or legacy SHA-256 reconciliation issues.


## 2026-12-24 — Folder Repair catalogue-path update failure for Unicode album paths

**Observed during runtime testing; investigate and fix before relying on this move operation.**

- Folder Structure Repair attempted to move `curated/Hakos Baelz/Pandæmonium/PSYCHO-Hakos_Baelz.mp3` to its indexed album folder, but reported `could not update the moved track catalogue path; folder moves were rolled back`. The operation reported one available move, zero artwork conflicts, and zero path collisions. The UI also stated that the containing folder did not match the indexed artist and/or album title, while preserving the original filename/disc subfolder and curated partition.
- Determine whether the mismatch originates in artist/album folder-name comparison (including Unicode normalization/case handling for `Pandæmonium`) or in the subsequent catalogue update. Do not assume the album title itself is invalid; preserve the exact Unicode metadata and intended folder name unless evidence demonstrates a genuine mismatch.
- The current handler updates `music_tracks.relative_path` and `path_hash` after the filesystem move. The schema enforces a unique constraint on `music_tracks.path_hash`; investigate whether a stale or missing catalogue row already owns the destination hash and causes the SQL update to fail. Also inspect any album-path update and transaction failure conditions.
- Stop hiding the underlying database error behind the generic `could not update the moved track catalogue path` message. Add safe, actionable diagnostics that identify the failing operation and database constraint/error without leaking secrets or sensitive connection details.
- Detect destination-path/hash conflicts before performing filesystem moves wherever possible. If a stale catalogue row is involved, reconcile it only when its identity and relationship to the moved track are conclusively established; never delete or overwrite an unrelated row merely to make the move succeed.
- Preserve the existing transaction and rollback safeguards: if catalogue updates cannot be committed, restore the original filesystem location. Retain path containment, symlink rejection, exact-one-row checks, curated/non-curated partition boundaries, original filename/disc-subfolder preservation, and file-integrity checks.
- Add regression coverage for Unicode album names (including `æ`), artist/album folder mismatch, destination path-hash already owned by a stale/missing row, destination hash owned by an unrelated live row, and catalogue update/commit failure after a filesystem move. Verify that safe conflicts are diagnosed before moving and every failed apply leaves both filesystem and catalogue consistent.
- Do not ask the user to rename `Pandæmonium`, alter its metadata, manually move the file, or reindex the catalogue as a workaround. Keep the existing file and catalogue state intact while investigating.

**Priority:** high — Folder Structure Repair currently cannot complete this valid-looking move and only reports a generic catalogue update failure.


## 2026-12-24 — Preferred artist display names and Folder Repair path safety

**Merged from PR #59 into `feature/navidrome-singles-collection` on 2026-12-24 (merge commit `7ce5a3e7a01f59b7d60b5337407dc3ce3607930b`). Pre-merge CI passed; post-merge image publication is being validated.**

- Add persistent, tenant-scoped preferred artist display names keyed by the MusicBrainz Artist ID. The canonical MusicBrainz identity and ordered credit remain authoritative; a preferred name is an explicit opt-in display/tag override, not an artist merge or replacement of the MBID.
- Expose preferred-name editing from Music Management track details for artist-credit entries that already have MusicBrainz IDs. Resetting a preference restores the canonical MusicBrainz name.
- Apply saved names individually when preparing verified release tags, including track ARTIST credits and album artist tags. Preserve every MusicBrainz Artist ID, role, ordering, and join phrase. For verified Singles, use the preferred primary artist for the `Singles - Artist` album/album-artist text while keeping the stable MBID-based collection identity.
- Add a tenant migration and regression coverage for preferred-name formatting and multi-artist credits. Existing metadata is not rewritten automatically; the existing verified-release repair/review workflow remains the explicit path for re-imprinting older verified files.
- Folder Structure Repair: compare artist and album folder components using Unicode NFC normalization plus case/whitespace normalization. This is comparison-only; it does not transliterate names (for example, `æ` remains distinct from `ae`) or rename existing folders.
- Before moving files, preflight each selected destination against the unique track and album `path_hash` indexes while locking the corresponding catalogue rows. A stale catalogue owner is reported with its row/path before any filesystem move. Preserve the existing journal, hash validation, symlink rejection, and rollback behavior; never delete or silently overwrite a conflicting catalogue row.
- Log the underlying database error for any unexpected catalogue-path update failure instead of returning only the generic message. Add regression tests for canonical Unicode comparisons and the `Pandæmonium/PSYCHO-Hakos_Baelz.mp3` no-op folder case, plus plan-selection validation.
- No catalogue reindex, music-file edit, metadata rewrite, or deployment is part of this implementation.


### 2026-12-24 — Album Repair post-verification refresh race (merged; runtime acceptance pending)

- Investigation found that Album Repair can have overlapping candidate/group fetches. A request started before a verification action can finish after the post-verification refresh and overwrite the newer React state with an older response. This matches the reported symptom where a manual browser refresh finally shows the correct state.
- Added monotonically increasing request generations for both the track queues and album-group queue. Only the newest request may update rows, totals, errors, or loading state; stale successes and failures are ignored. This also prevents an earlier tab/filter/page request from overwriting the currently requested view.
- When **Display Verified Releases** is enabled, verified rows now receive an explicit green **Verified** label in the first column rather than appearing as an unlabelled, non-selectable row. When it is disabled, the server-filtered outstanding queue should remove verified rows after the authoritative refresh.
- Verification remains non-optimistic: the row is not promoted or removed based only on the button click. The existing post-save metadata workflow and durable evidence snapshot synchronization must succeed before the final queue refresh is considered complete. Failed evidence sync continues to block completion and retains its retry path.
- Frontend package currently has a production build script but no component-test runner. CI frontend build plus manual runtime acceptance is required for Single and Album/EP flows: no-tag-change path, Keep path, both display-verified toggle states, and deliberately delayed/out-of-order requests. Confirm the latest result wins, outstanding rows disappear, visible verified rows show green status, and selection/filter/page/scroll remain intact.
- This is a UI request-ordering fix only. It does not alter verification ledger data, file contents, metadata, or reindex behavior.


### 2026-12-24 — PR #59 merged

- Preferred artist display-name overrides, Unicode NFC folder comparisons, folder-repair path-hash preflight/locking and diagnostics, and Album Repair latest-request-wins refresh protection are merged in `7ce5a3e7a01f59b7d60b5337407dc3ce3607930b`.
- Pre-merge validation run #51547517877 passed Go tests, Go lint, Docker build, and ZimaOS Compose validation/bootstrap.
- No catalogue reindex, ZimaOS deployment, or automatic rewrite of existing music files/metadata was performed.
- Manual runtime acceptance remains required for preferred-name imprinting, the Pandæmonium/PSYCHO folder-repair case, and Album Repair Single plus Album/EP refresh flows. Keep legacy Single SHA mismatch reconciliation as a separate unresolved priority.
- The post-merge Actions run must publish `ghcr.io/t9511891-star/explo:navidrome-singles-test`; confirm the registry image exists before telling the user it is ready to deploy.


## 2026-12-24 — Cross-release verification snapshot reconciliation failure (blocking; investigation deferred)

**User reports that the revalidation problem affects verified Singles, EPs, and Albums, not only BALALAIKA or legacy Singles.** Within each release type, some records remain correctly verified while others are reported as requiring revalidation. The user has confirmed that they selected **Keep changes** after metadata imprinting, yet the affected entries continue to require revalidation even after a hard browser refresh.

- Treat this as a shared verification/evidence lifecycle defect across all release types. Do not assume a Single-specific or Album-specific root cause, and do not close this based on the earlier UI latest-request-wins refresh fix.
- Investigate the complete lifecycle for both track-scoped Single verification and album-scoped EP/Album verification: review-time evidence and live/catalogue hashes; durable verification ledger insertion/update; metadata preview/apply; Keep/Restore finalization; post-finalization snapshot synchronization; and the subsequent Verified Metadata Repair queue/Album Repair scan read path.
- Compare successful and failing records within each release type. Capture verification IDs, source scope (track/album), release IDs/types, track IDs, album IDs, ordered track paths, review evidence JSON/hash, saved per-track SHA-256, current catalogue SHA-256, fresh on-disk SHA-256, and the exact ledger rows selected by the queue. Identify the first lifecycle transition where successful and failing records diverge.
- Audit the track-scoped and album-scoped snapshot-refresh handlers independently, including request scope/IDs, SQL lookup predicates, rows affected, transaction commit, evidence JSON replacement, and whether later queue reconstruction reads the same updated record or a stale/legacy record takes precedence. A successful HTTP response alone is not sufficient; verify the persisted state by reading it back and then running the ordinary queue/scan path.
- Determine whether metadata-only tag writes, Keep/Restore backup finalization, catalogue scan timing, duplicate/superseded ledger entries, or reindex-era evidence formats explain why some records of every release type remain valid while others become stale. Do not assume a whole-file hash change is safe merely because audio playback appears unchanged.
- Add end-to-end regression coverage for freshly verified and Kept Singles, EPs, and Albums, including cases with no metadata changes, metadata changes followed by Keep, Restore, duplicate/superseded verification records, and a deliberately modified file after verification. Successful unchanged files must remain verified after queue refresh and ordinary scan; genuine file modifications must still require revalidation.
- Preserve all current safeguards: tenant path containment, symlink rejection, regular-file checks, unique track/release identity mapping, SHA-256 validation, backup/rollback, explicit confirmation, and durable verification decisions. Never silently advance a saved hash, auto-approve a changed file, delete a conflicting ledger row, or weaken checks to suppress warnings.
- **No user action is required until investigation resumes.** The user is currently unavailable to test or provide additional runtime evidence; keep the issue documented and do not deploy, reindex, or modify existing music files/catalogue records as part of this deferred note.

**Priority:** blocking for verification reliability across Singles, EPs, and Albums. Catalogue reindex remains deferred until this and the other verification defects are resolved and validated.


### 2026-12-24 — Verification snapshot reconciliation: durable scope lookup hardening

- Investigation found an inconsistency in the album/EP post-imprint snapshot refresh path: confirmation writes durable evidence using the relational `source_album_id` / `source_track_id` scope, but the refresh endpoint located album evidence by extracting `albumId` from `evidence_json`. The track-scoped Single path already used the relational scope columns.
- Changed the album/EP refresh lookup to use `source_album_id = albumId` and `source_track_id = 0`, matching the durable ledger's unique scope key and the original confirmation write. This avoids making successful reconciliation depend on the shape of historical JSON payloads.
- Added a regression guard that asserts both Single and Album/EP refresh lookups use their respective durable scope columns and never use JSON payload fields as lookup keys.
- This is a targeted hardening fix, not yet proof that every reported cross-release revalidation case is resolved. Continue tracing Keep/Restore finalization, exact ledger row selection, and subsequent queue reads; add end-to-end coverage for Single, EP, Album, duplicate/superseded evidence and genuine file changes.
- No verification decisions are rewritten, no saved SHA-256 values are advanced automatically, and no files or catalogue data are changed by this code change. Existing path containment, symlink checks, and actual-byte SHA-256 comparisons remain required.
- Do not deploy or reindex until CI passes and the remaining cross-release lifecycle is validated. Catalogue reindex remains deferred.


### 2026-12-24 — Single snapshot reconciliation after accepted filename changes

- Continued the Single-specific investigation and found a second concrete lifecycle gap: accepting a metadata repair can safely rename a track file when a romanised title is applied. The metadata-repair accept handler updates the catalogue path, but the durable Single evidence still contains the pre-rename path.
- The Single snapshot refresh previously required the current catalogue path to equal the saved review path exactly. As a result, a successful Keep operation could leave the durable evidence snapshot stale even though the same catalogue track had only been renamed by the accepted repair.
- Updated the Single refresh path to lock and load the current catalogue track path and its MusicBrainz recording/release-track IDs. A changed path is followed only when at least one immutable ID was saved in the reviewed evidence and every saved immutable ID matches the current catalogue row. Legacy evidence without immutable IDs, missing IDs, conflicting IDs, unsafe paths, symlinks, missing files, and non-regular files remain blocked.
- When that identity check succeeds, the handler hashes the current file at its safely resolved catalogue path and atomically updates the evidence path, whole-file SHA-256, catalogue hash, and durable ledger row. The ledger update is constrained again by verification ID, source scope, release ID and verified decision, and must affect exactly one row.
- Added regression tests for matching IDs, mismatched IDs, missing IDs, and legacy evidence without immutable IDs.
- This addresses the accepted-romanised-filename path specifically. Continue validating the wider Single lifecycle and compare against EP/Album behaviour; do not infer that every reported case has this cause.
- No existing verification record or media file is rewritten by the code change itself. No reindex or deployment; preserve all path containment, symlink, regular-file, SHA-256 and explicit Keep/Restore safeguards.
## 2026-12-27 — Next priorities: playlist lifecycle, download artwork, album naming, and cover verification

The following issues are the next coordinated work items. Implement them with the existing catalogue, metadata, download, and file-integrity safeguards; keep each independently testable and do not treat UI status as proof that an underlying operation succeeded.

### 1. Playlist download lifecycle visibility

- Make each playlist entry visibly report its actual lifecycle state: **Queued**, **Downloading**, **Downloaded**, and a clear failure/retry state where applicable.
- Ensure state transitions are driven by the real download queue and worker results, not optimistic UI assumptions. A queued item must remain distinguishable from an active transfer, and Downloaded must only appear after the download and required post-download processing have completed successfully.
- Preserve the existing Already Downloaded / Possible Match selection rules and duplicate-detection safeguards. Do not mark an item downloaded merely because a possible match exists.

### 2. Playlist downloads must use the complete enrichment and artwork pipeline

- Trace playlist-triggered downloads end to end and verify that they use the same enrichment pipeline as other Explo downloads, including metadata enrichment, artwork lookup, embedding, and applicable post-download processing.
- Investigate the report that playlist downloads are missing cover art. Identify whether artwork lookup is skipped, fails, is not propagated to the download worker, or is not embedded/persisted.
- Make artwork lookup and embedding outcomes observable. A failed or unavailable artwork lookup must be reported accurately; do not silently claim artwork was saved.
- Add regression coverage proving that a playlist download follows the normal enrichment path and that successfully found artwork is embedded and persisted without corrupting the audio file or overwriting valid existing artwork unexpectedly.

**Initial code-path investigation (read-only; no enrichment code changed):**

- Playlist entries copy yt-dlp's `thumbnail` field into `SearchTrackResult.CoverURL`. The selected entry is serialized into the private temporary download queue, and `loadCustomTracks` maps that value back to `models.Track.CoverURL`.
- The playlist endpoint delegates to `HandleDownloadSearchedTracks`; that handler starts the normal CLI run with `DISCOVERY_SERVICE=ytmusic`. The CLI loads the custom queue and calls `discovery.EnrichYTMusicMetadata` for custom playlist tracks as well as ordinary YouTube Music discovery results. This includes the existing MusicBrainz recording/release lookup and Cover Art Archive lookup.
- Individual-video URL downloads also delegate to `HandleDownloadSearchedTracks`, so playlist and direct-video downloads share the same queue and enrichment entry point.
- The YouTube downloader embeds `CoverURL`/`CoverPath` when `EMBED_COVER_ART` is enabled (default: true). It downloads the cover image before passing it to FFmpeg; missing or unavailable artwork is logged and the audio is still saved without an embedded cover.
- **Not yet established:** whether the live playlist response supplies a usable `thumbnail` for each affected entry, whether the image download succeeds, and whether the resulting audio file contains the embedded picture. Also, the enrichment function short-circuits MusicBrainz work when its metadata-completeness predicate is already satisfied, so a track with complete MB tags but no cover may not trigger a fresh Cover Art Archive lookup.
- Next investigation: compare one affected playlist entry's preview/cache fields, worker logs (including artwork warnings), the effective `EMBED_COVER_ART` setting, and the resulting file's embedded-picture stream against a successful direct-video or ordinary YouTube Music download. Do not modify the enrichment pipeline while isolating the cause.

### 3. Folder Repair: safely reconcile stale catalogue ownership of destination paths

- Continue the unresolved curated/Hakos Baelz/Pandæmonium conflict: the destination is reported as already claimed by catalogue album 19 at the same path, preventing the move of PSYCHO-Hakos_Baelz.mp3.
- Diagnose why the stale-owner preflight/reconciliation introduced for Folder Structure Repair has not resolved this real case. Surface the conflicting album's identity, live/missing state, indexed path, associated tracks, and the exact reason it is considered an owner.
- Provide a reviewable, explicit reconciliation operation that can retire or correct a demonstrably stale catalogue path claim while preserving album/track identity and verification relationships. Do not delete an unrelated live album, overwrite a unique path owner, or mutate the catalogue based only on matching path text.
- Preflight all destination path/hash constraints before filesystem changes. Preserve transactionality, file hashes, backups/journal, rollback, path containment, symlink rejection, exact-row checks, original filename/disc subfolder, and curated/non-curated partition boundaries.
- Add regression coverage for this exact Pandæmonium/PSYCHO case, a genuinely stale/missing owner, an unrelated live owner, and failures during catalogue update/commit. Never ask the user to manually delete catalogue rows, rename the album, move files, or reindex as a workaround.

### 4. Preferred album display names in Album Metadata Review

- Add a persistent **Preferred album name** input for every album in **Repair → Album Repair → Album Metadata Review**, positioned directly beneath the MusicBrainz release input.
- Match the usability and save/reset behaviour of Preferred Artist Name, while keeping preferred album naming a separate concept from MusicBrainz release title, release ID, release group, and canonical catalogue identity.
- Apply an explicitly saved preferred album name only in the intended display/tag/folder-name workflows. Preserve canonical release identity and verification evidence; do not silently rewrite existing files. Existing tracks should be updated only through an explicit preview/backup-backed apply workflow with Keep/Restore safeguards.
- Ensure preferred album names survive catalogue rebuild/reindex and are tenant-scoped. Add tests for persistence, reset to canonical name, Unicode names, and interaction with verified Single/EP/Album metadata and folder repair.

### 5. Cover-song identification, original-song matching, and approval

- Treat a **cover** as a song performed by an artist different from the artist who originally performed/released the song. This work is about musical cover versions, not cover artwork.
- Detect likely cover recordings and identify the original song and original performing artist using MusicBrainz relationships and other reliable matching evidence. Surface the evidence and confidence so uncertain matches are not presented as facts.
- Provide a review flow to inspect the proposed original song/artist, compare it with the current recording, and manually search for or assign the correct original when automatic matching is inconclusive.
- Let the user explicitly approve or reject the cover relationship and mark an approved relationship as curated. Preserve the covering artist as the actual performing artist; store the original artist/song as a separate relationship and never replace the recording's artist credit with the original artist.
- Keep cover approval independent from MusicBrainz release verification. Approving a cover relationship must not verify a release, alter release identity, or bypass artist-credit, recording, track, and durable-evidence checks.
- Persist approved relationships with stable identity and tenant isolation so they survive catalogue rebuild/reindex and ordinary metadata repair. Do not infer or overwrite relationships solely from title similarity.
- Add regression coverage for confirmed covers, original recordings (not covers), ambiguous matches, multiple cover versions, artist-name collisions, manual correction, persistence/reindex, and ensuring the performing artist and release-verification state remain unchanged.



**Priority:** these five workstreams are the next coordinated priorities. Keep the existing verification and reindex blockers in force: do not reindex, deploy to production, or rewrite existing media/catalogue data as part of planning these items. Validate each change with CI and the dedicated explo-test runtime before considering it complete.


## CRITICAL — Reindex must never destroy verification or preferred-name data

A catalogue reindex is a rebuild of transient catalogue rows, **not** a reset of user decisions. This is a blocking invariant for every reindex implementation and must be validated on both successful reindex and failed-reindex rollback.

Reindex must preserve and reattach:
- Explicit MusicBrainz release verifications, verified release identities, ordered artist-credit IDs, recording/release-track relationships, verification evidence, and file-snapshot history.
- Approved cover-song relationships, original-song/original-artist identity, covering-artist identity, and the separate cover-release verification ledger. Cover approval must never be treated as release verification.
- Preferred artist names and preferred album names, including their stable IDs and canonical identity mappings.
- Preferred album artwork source/selection and the persistent artwork stored with the album files.

Implementation requirements:
- Keep the verification and preference ledgers outside the tables that reindex drops/rebuilds; preserve them through both the successful rebuild and rollback path.
- Rebuild transient catalogue references from embedded file tags and durable IDs. Where a tag is absent, reattach by a unique MusicBrainz release identity or unique canonical identity; if more than one candidate matches, leave the relationship unresolved and preserve the ledger rather than guessing.
- A cover collection must retain its `Covers - <Covering Artist>` album identity and must not be overridden by a preferred album name belonging to the original release.
- Never use reindex as a troubleshooting shortcut. The existing track-verification blockers must be fixed and validated before the user runs it.

## 2026-12-28 — Corrected workstream requirements and implementation status

### Preferred album names and artwork (item 4 clarification)
- Album/release entries in Album Metadata Review are expandable/clickable. The expanded controls contain a preferred album name, custom cover-art upload, MusicBrainz artwork lookup, and YouTube Music artwork lookup; do not add another permanently visible field below the release input.
- The preferred name must be written into audio-file `ALBUM` tags so Navidrome and its clients display it, with a stable Explo preference ID so the catalogue can reattach the preference after reindex.
- Artwork selection must use preview, safe apply, backup, Keep/Restore, and durable persistence. Artwork lookup or selection must not imply release verification.

### Cover songs (item 5 correction)
- This means a song recording performed by an artist other than the original performer, **not cover artwork**. It is a fourth category under Album Repair.
- Allow manual cover approval even when the covering artist, recording, or release is absent from MusicBrainz. Preserve the covering artist as the actual performing artist and store original title, original artist, optional original artist IDs, and optional original recording ID separately.
- Marking a track as a cover writes the performing artist as the track artist, sets the album to `Covers - <Covering Artist>`, and stores the original-song metadata in dedicated tags/relationship records. The original recording and cover must remain separate, independently downloadable library entries.
- Cover approval and cover-release verification are separate actions. A user can verify a release with manual evidence when MusicBrainz has no matching release; cover approval must not automatically verify it.
- Add `Allow Cover Downloads` to every Find Tracks category. A same-title/different-performing-artist library match requires the checkbox and a separate confirmation naming the existing song. Do not relax exact same-title/same-artist duplicate protection or modify the original file.

### Current development progress (not yet CI/runtime validated)
- Added durable preferred-album and cover-song schemas and reindex-preserved ledgers; added scanner restoration for preferred artist names and preferred album names, with ambiguous fallback identities deliberately left unresolved.
- Added expandable Album Metadata Review controls for preferred album names and custom/MusicBrainz/YouTube Music artwork, using the existing metadata/artwork proposal and rollback workflow.
- Added the fourth Covers review category, manual original-song/artist assignment, metadata preview/approval, and independent release verification with manual evidence.
- Added the `Allow Cover Downloads` confirmation path to search-result, direct-URL, and playlist downloads. Playlist previews leave possible cover matches unselected unless the override is enabled.
- **Playlist enrichment recheck (2026-12-28):** confirmed again on the PR #63 branch that playlist entries copy yt-dlp's `thumbnail` into `CoverURL`, then delegate through the shared searched-track handler and temporary queue with `DISCOVERY_SERVICE=ytmusic`; `main.go` calls `EnrichYTMusicMetadata` for custom playlist queues. The YouTube downloader embeds an available `CoverURL`/`CoverPath` when `EMBED_COVER_ART=true` (the default), and warns/saves without embedded art when the image is unavailable. **A concrete gap is confirmed:** `hasCompleteMusicBrainzMetadata` does not consider artwork; when metadata is already complete, enrichment exits before attempting the MusicBrainz Cover Art Archive lookup. Therefore, a playlist entry with no thumbnail and otherwise complete MusicBrainz tags can finish without any artwork lookup. No enrichment or downloader code was changed. Remaining reproduction: verify the no-thumbnail/complete-metadata case and a failed image retrieval against the resulting audio file and event logs.
- **Playlist per-track progress:** the playlist preview now shows the live per-track state from the existing structured download events (`Queued`, `Enriching metadata`, `Downloading`, `Downloaded`, `Already in library`, `Failed`, or `Check output`). The preview's already-downloaded rows remain explicitly labelled. This is implemented without changing the downloader or enrichment pipeline; it still needs a live mixed-result playlist validation.
- Still outstanding: reproduction of missing playlist thumbnail/artwork retrieval/embedding failures; final safe Pandæmonium stale-owner reconciliation and MariaDB-backed validation; end-to-end Navidrome validation.
- Do not mark this work complete until CI, full Go tests/lint, frontend build, Docker build, ZimaOS Compose validation, and the dedicated test runtime have passed. Do not reindex or deploy to production as part of this work.

## 2026-12-28 — Concrete cover queue and existing album-owner reconciliation (CI pending)

- **Covers / Display Verified Releases:** the candidate query now resolves the latest verification through the resolved durable relation ID, with a direct track-pointer fallback if the relation row itself is absent. When the checkbox is enabled, verified rows are sorted to the top of the current page so they cannot remain hidden behind the first 100 alphabetically sorted unverified tracks. The UI now shows a per-row **Verified release** marker and a verified count for the page. The earlier stale-pointer fallback alone was insufficient; this is the additional queue-visibility correction. Validate with an existing verified relation, a stale track pointer, a missing relation-row fallback, and more than 100 unverified candidates.
- **Pandæmonium / album 19:** folder repair no longer treats every existing destination directory as proof that an album owner is stale. If the destination is already owned, the preflight now compares both catalogue album identities (title, album artist identity/credit, MusicBrainz release and release-group IDs, and curated partition). Only a strict matching identity may reuse the existing owner row; the moving track is then reassigned to that album ID while retaining its track ID, file hash, metadata, and verification/playlist relationships. Ambiguous identities, differing release IDs, differing artists/partitions, symlinks, non-directory destinations, and unreadable filesystem state remain blocked. The old tombstone flow remains limited to an exact absent destination with no live tracks and explicit confirmation.
- Added focused tests for strict album identity matching and non-matching releases/artists/partitions. Full MariaDB-backed handler tests are still required to prove the PSYCHO case and transactional rollback before this is considered fixed.
- **No user files or live catalogue rows were changed by these code edits.** No reindex or production deployment. Keep the issue open until CI passes and the stable test-image build is published and the user confirms the live PSYCHO move and verified-release toggle.


## 2026-12-28 — Corrected CI test syntax failure

- Run #2498 failed because the no-release-identity assertion in `folder_repair_handlers_test.go` was accidentally placed after the test function's closing brace. This produced a Go syntax/type-check error and consequently failed Go lint, Go tests, and the Docker build.
- Moved the assertion inside `TestSameAlbumPathIdentityAllowsOnlyExactStableAlbumMatch` and pushed commit `25f5998e5256151a36fc957f9cf465284d0cdd03`.
- Validation rerun #2499 is in progress. No image was published from the failed run; the stable test-image tag must not be considered updated until the publish job succeeds.


## 2026-12-28 — Reworked stale album ownership scan and Covers verified-release filter (validation pending)

### Folder Structure Repair — stale album path integrity
- Added a catalogue-backed scan of album rows (including rows already marked missing) and their live-track counts. An album path with no files is now surfaced as a file-integrity finding: it becomes a separate **Clear stale catalogue album entry (folder contains no files)** operation when the album has zero live catalogue tracks, or a path conflict explaining why automatic clearing is blocked when live track rows remain.
- The operation carries the exact album ID, recorded relative path, and path hash from the scan. Apply locks the album row, rechecks its exact path/hash, and rechecks that it still has zero live tracks before changing anything.
- Applying the operation moves only the catalogue path claim to a unique __stale_catalogue__/album-<id> tombstone and marks the album row missing. The album row and its relationships are retained; no media is deleted or moved by the cleanup operation.
- Stale-owner operations are applied before track moves in the same selection, so a subsequent move into the now-unclaimed folder does not invalidate the cleanup check. Folder Repair's existing empty-folder cleanup remains separate, and folders targeted by a track move are not independently removed.
- Added service tests for an empty stale owner, preservation of its physical folder, and rejection when the folder contains a file or the album still has live tracks. The UI now labels this operation explicitly and keeps it selected with the other scan operations by default.
- This remains conservative: albums with any live catalogue tracks are not auto-cleared, even if the folder itself is empty. The PSYCHO/album 19 live-track count must be established by the scan before the operation can be offered. No catalogue rows or user files were changed by these code edits.

### Album Repair → Covers — shared verified-release filter
- Extracted the **Display Verified Releases** control into one shared UI component and reused it across all four Album Repair categories. Covers now uses the same checkbox presentation and checked-state callback pattern as the three established categories.
- Updated the Covers verification lookup to resolve the latest ledger row by verification timestamp and ID, and to match verification records through both the resolved durable relation ID and the track's embedded relation ID. This covers stale track pointers where the relation row is missing or where the relation row found by source track has a different ID.
- The Covers query still keeps verified releases hidden by default and includes them when the shared toggle is enabled; verified entries sort to the top of the page. The displayed verified count remains page-scoped.
- These changes require Go tests/lint, frontend build, Docker build, ZimaOS Compose validation, and a live test with verified covers both with matching and stale relation pointers. Do not mark the filter fixed until the actual previously verified cover records appear in the Covers queue.
- No reindex, production deployment, or live catalogue/file mutation has been performed.


### CI snapshot — 2026-12-28
- Run #2515 (commit 495c4eb0) passed Go tests, Go lint, frontend build, Docker build, and ZimaOS Compose validation. Its cover/folder test-image publish job was still running when this snapshot was written.
- Run #2517 (commit 66eda4a2) passed Go tests, Go lint, Docker build, and ZimaOS Compose validation, including the new empty-folder/live-track integrity-conflict regression test. Its test-image publish job was still running.
- Latest run #2519 (commit fd83fc0e, including the updated Folder Repair integrity-issue label) has passed Go lint, Docker build, and ZimaOS Compose validation; Go tests are still running.
- The feature-branch publish workflow targets the stable ghcr.io/t9511891-star/explo:test-image tag. Do not tell the user to update ZimaOS until the latest validated commit's publish job completes successfully.


## 2026-12-28 — PSYCHO runtime confirmation and Covers query follow-up

- **PSYCHO / Folder Structure Repair:** the user confirmed that the PSYCHO move now succeeds. The scan reportedly cleared more than 40 stale catalogue entries. Treat the observed PSYCHO move as runtime-validated; retain the broader stale-entry safeguards and do not infer that every folder-repair edge case is resolved.
- **Covers verified-release visibility:** the user reports that the Covers queue still appears unchanged after enabling Display Verified Releases. Inspection found that the verification lookup considered only the single relation row selected for the track plus the track's embedded relation ID. When a track has multiple historical durable cover-relation rows, a verification attached to another row for the same source track could be missed.
- Updated the candidate query to look up the latest verification across every durable cover-relation ID whose `source_track_id` is the candidate track, as well as its embedded relation ID. The latest decision still controls visibility, so a newer rejected/unresolved decision does not get overridden by an older verified decision.
- This is a targeted backend correction, not yet validated. Add/confirm regression coverage for multiple relation rows with verification on a non-selected historical row, then require Go tests/lint, frontend build, Docker build, Compose validation, and live ZimaOS acceptance. The Covers filter remains open until the user's previously verified covers actually appear.
- No reindex, production deployment, or live catalogue/file mutation was performed.
