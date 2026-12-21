-- Keep the source/original title separate from display variants and preserve
-- the complete ordered MusicBrainz artist-ID credit on each track.
ALTER TABLE music_tracks
    ADD COLUMN IF NOT EXISTS title_original VARCHAR(512) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS musicbrainz_artist_ids VARCHAR(4096) NOT NULL DEFAULT '';

-- Existing rows predate the separate field; retain their exact indexed title as the safe fallback.
UPDATE music_tracks SET title_original = title WHERE title_original = '';
UPDATE music_tracks SET musicbrainz_artist_ids = musicbrainz_artist_id WHERE musicbrainz_artist_ids = '' AND musicbrainz_artist_id IS NOT NULL;
