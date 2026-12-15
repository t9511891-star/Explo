-- Preserve complete ffprobe metadata and the common normalized fields needed by Music Management.
ALTER TABLE music_tracks
    ADD COLUMN IF NOT EXISTS title_translated VARCHAR(512) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS title_romanized VARCHAR(512) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS artist_translated VARCHAR(1024) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS artist_romanized VARCHAR(1024) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS original_date VARCHAR(32) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS genres TEXT NULL,
    ADD COLUMN IF NOT EXISTS isrcs_json LONGTEXT NULL,
    ADD COLUMN IF NOT EXISTS media VARCHAR(128) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS track_total SMALLINT UNSIGNED NULL,
    ADD COLUMN IF NOT EXISTS disc_total SMALLINT UNSIGNED NULL,
    ADD COLUMN IF NOT EXISTS musicbrainz_artist_id CHAR(36) NULL,
    ADD COLUMN IF NOT EXISTS musicbrainz_album_id CHAR(36) NULL,
    ADD COLUMN IF NOT EXISTS musicbrainz_release_group_id CHAR(36) NULL,
    ADD COLUMN IF NOT EXISTS musicbrainz_album_artist_id CHAR(36) NULL,
    ADD COLUMN IF NOT EXISTS artist_credit_needs_review BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS artist_credit_review_reason TEXT NULL,
    ADD COLUMN IF NOT EXISTS metadata_json LONGTEXT NULL;

ALTER TABLE music_albums
    ADD COLUMN IF NOT EXISTS title_translated VARCHAR(512) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS title_romanized VARCHAR(512) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS original_date VARCHAR(32) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS musicbrainz_album_artist_id CHAR(36) NULL,
    ADD COLUMN IF NOT EXISTS metadata_json LONGTEXT NULL;
