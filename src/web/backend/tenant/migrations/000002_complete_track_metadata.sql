-- Preserve complete ffprobe metadata and the common normalized fields needed by Music Management.
ALTER TABLE music_tracks
    ADD COLUMN title_translated VARCHAR(512) NOT NULL DEFAULT '',
    ADD COLUMN title_romanized VARCHAR(512) NOT NULL DEFAULT '',
    ADD COLUMN artist_translated VARCHAR(1024) NOT NULL DEFAULT '',
    ADD COLUMN artist_romanized VARCHAR(1024) NOT NULL DEFAULT '',
    ADD COLUMN original_date VARCHAR(32) NOT NULL DEFAULT '',
    ADD COLUMN genres TEXT NULL,
    ADD COLUMN isrcs_json LONGTEXT NULL,
    ADD COLUMN media VARCHAR(128) NOT NULL DEFAULT '',
    ADD COLUMN track_total SMALLINT UNSIGNED NULL,
    ADD COLUMN disc_total SMALLINT UNSIGNED NULL,
    ADD COLUMN musicbrainz_artist_id CHAR(36) NULL,
    ADD COLUMN musicbrainz_album_id CHAR(36) NULL,
    ADD COLUMN musicbrainz_release_group_id CHAR(36) NULL,
    ADD COLUMN musicbrainz_album_artist_id CHAR(36) NULL,
    ADD COLUMN artist_credit_needs_review BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN artist_credit_review_reason TEXT NULL,
    ADD COLUMN metadata_json LONGTEXT NULL;

ALTER TABLE music_albums
    ADD COLUMN title_translated VARCHAR(512) NOT NULL DEFAULT '',
    ADD COLUMN title_romanized VARCHAR(512) NOT NULL DEFAULT '',
    ADD COLUMN original_date VARCHAR(32) NOT NULL DEFAULT '',
    ADD COLUMN musicbrainz_album_artist_id CHAR(36) NULL,
    ADD COLUMN metadata_json LONGTEXT NULL;
