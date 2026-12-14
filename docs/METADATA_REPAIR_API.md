# Metadata repair API

Phase 3 now includes tenant-scoped, review-first metadata repair and a read-only library integrity scan. Scans never change or delete files. Metadata repair is exposed through the Music Search interface for tracks with missing tags.

## Safety model

- Every operation uses the authenticated tenant's server-resolved music and data roots. Request bodies cannot select a user, root directory, or absolute file path.
- Track paths are relative to the tenant's music root. Path traversal, symlinks, and non-regular files are rejected.
- A preview records the original file's SHA-256 and metadata before any write.
- Applying a proposal first creates and verifies a private backup, then remuxes to a temporary file with FFmpeg stream-copy, verifies the source did not change, and atomically replaces the track.
- The backup remains available while the proposal is in the `applied` state.
- The user must explicitly accept or restore the result. Acceptance removes the backup; restoration replaces the file with the verified original.
- If the track changes after preview or after application, apply/accept/restore fail with a conflict instead of overwriting the external change.

Proposal state transitions:

```text
pending --apply--> applied --accept--> accepted
                         \--restore-> restored
```

Accepted and restored proposals cannot be applied again.

## Endpoints

All endpoints require an authenticated, ready tenant. Mutating requests use the existing CSRF protection.

### Create a proposal using MusicBrainz enrichment

`POST /api/ui/metadata/repair/suggest`

Request:

```json
{
  "path": "non-curated/Artist/Album/track.flac"
}
```

The service reads the existing tags and duration, then reuses Explo's MusicBrainz enrichment pipeline to find a version-safe recording match. It returns a proposal for review; it does not modify the track.

Existing MusicBrainz IDs are deliberately re-resolved against title, artist, and duration rather than blindly trusted for an existing library file.

For Japanese or Chinese titles, if the matched provider title is Latin-script while the existing title contains CJK characters, the proposal keeps the existing title and offers the provider title as `title_romanized`. It also proposes `original_title` if that tag is not already present. Translation is not generated automatically.

### Create a manual metadata proposal

`POST /api/ui/metadata/repair/preview`

Request:

```json
{
  "path": "non-curated/Artist/Album/track.flac",
  "metadata": {
    "title": "Corrected title",
    "album_artist": "Album artist",
    "date": "2021-04-16"
  }
}
```

Supported fields:

- `title`, `original_title`, `title_romanized`, `title_translated`, `language`
- `artist`, `album`, `album_artist`, `artist_sort`
- `date`, `original_date`, `original_year`
- `genre`, `track`, `track_total`, `disc`, `disc_total`, `media`
- `release_type`, `release_status`
- `musicbrainz_track_id`, `musicbrainz_album_id`, `musicbrainz_artist_id`
- `musicbrainz_album_artist_id`, `musicbrainz_release_group_id`, `musicbrainz_release_track_id`
- `composer`, `comment`

Values are strings. An empty value requests that the corresponding tag be cleared. Only fields that differ from the current tags appear in the returned `changes` list.

### Review and decide

- `GET /api/ui/metadata/repair/{id}` — retrieve the proposal and its current status.
- `POST /api/ui/metadata/repair/{id}/apply` — apply the reviewed proposal after creating a verified backup.
- `POST /api/ui/metadata/repair/{id}/accept` — confirm the result and remove its rollback backup.
- `POST /api/ui/metadata/repair/{id}/restore` — restore the original file if the applied result is rejected.

The API response exposes the current/proposed tags, field-by-field changes, and status. Internal hashes and backup paths are never returned.

### Library integrity scan

`POST /api/ui/library/integrity/scan` scans only the authenticated tenant's music root. It returns:
- Audio files scanned and skipped, plus per-file inspection errors.
- Tracks missing title, artist, or album tags.
- Tracks without embedded artwork or a conventional cover image in their album directory.
- Exact duplicates grouped by SHA-256.
- Possible duplicate recordings where normalized title/artist and duration match. When `fpcalc` is available, Chromaprint is used to verify these candidates; a high similarity score is reported as an audio-fingerprint match. If fingerprint calculation is unavailable, the scanner only reports a lower-confidence metadata candidate when all fingerprints in that candidate group fail.

The scan does not delete, move, tag, or rewrite files. Symlinks and non-regular files are skipped, and all reported paths are relative to the tenant music root. The current candidate pre-filter requires matching normalized title and artist, so audio-identical files with completely different metadata may not be grouped yet.

## Runtime requirements and remaining scope

The application image uses `ffprobe` and `ffmpeg` for metadata inspection and repair. Chromaprint's `fpcalc` is installed where the Alpine architecture package is available; the scanner falls back to explicitly labelled metadata-only candidates if fingerprinting cannot run. Existing-track artwork replacement and artwork-source selection are not yet part of the repair workflow. The integrity UI and metadata proposal/apply/accept/restore flow are available in Music Search.
