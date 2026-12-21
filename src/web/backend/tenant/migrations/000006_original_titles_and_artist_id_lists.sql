-- Keep the source/original title separate from display variants and preserve
-- the complete ordered MusicBrainz artist-ID credit on each track.
ALTER TABLE music_tracks
    ADD COLUMN IF NOT EXISTS title_original VARCHAR(512) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS musicbrainz_artist_ids VARCHAR(4096) NOT NULL DEFAULT '';
