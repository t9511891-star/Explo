# Search metadata, artwork, and ReplayGain

## Search-result details

The single-search and multi-search result rows share the same details panel. Opening it performs a read-only MusicBrainz recording lookup and, when a release match is found, a Cover Art Archive lookup. It does **not** invoke the download-time metadata enrichment pipeline.

The panel displays the YouTube Music result fields and the MusicBrainz metadata returned for the matched recording/release. Artwork choices are:

- YouTube Music thumbnail URL
- MusicBrainz / Cover Art Archive image URL, when available
- A custom JPEG, PNG, or WebP upload (maximum 10 MiB)

Provider image dimensions are read from the loaded image. The largest pixel area is selected by default; YouTube Music wins a tie. Custom uploads are stored under the authenticated user's private data directory, validated with `ffprobe`, and rechecked before they are accepted into a download queue.

## Readable title and artist alternatives

Search results retain the original title and artist. Japanese and Chinese romanisation suggestions are generated when supported by the installed transliteration libraries. The selected display tag is written in the form:

`Original title - Romanised title`

The original value is also written to `ORIGINALTITLE` / `ORIGINALARTIST`. Romanised, translated, and manually supplied alternatives use separate custom tags. When MusicBrainz provides an English/localized alias, it is offered as a translation suggestion; otherwise the translation field is available for manual entry. Explo does not call an external machine-translation service.

The download API accepts `titleSuffix`, `titleSuffixType`, `artistSuffix`, `artistSuffixType`, `coverPath`, and `musicBrainzTrackId`. Suffix text is limited to 300 Unicode characters and its type is validated server-side.

## ReplayGain

The authenticated endpoint `POST /api/ui/library/replaygain` starts the packaged RSGain executable against that user's music root. It uses Easy Mode with two worker threads and `--skip-existing`. The library layout is expected to contain one album per directory so RSGain's album gain calculation is meaningful. Symlinked paths are rejected before the scan to keep it inside the tenant's allocated music root.

RSGain writes ReplayGain 2.0 metadata tags and leaves audio streams untouched. Progress is surfaced through the existing run-output stream. The operation shares the normal run lock, so it cannot overlap an Explo download/discovery run.

## Routes

- `POST /api/ui/search/metadata`: JSON body with `title`, `artist`, optional `album`, and `durationMs`; returns a read-only MusicBrainz preview.
- `POST /api/ui/search/artwork`: multipart form field `artwork`; returns private `coverPath`, detected MIME type, width, and height.
- `POST /api/ui/library/replaygain`: starts RSGain for the authenticated user's library.