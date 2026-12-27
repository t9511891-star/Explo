-- Durable cover-song relationships are independent of rebuildable track rows.
-- A relation ID is embedded in the cover file as EXPLO_COVER_RELATION_ID; the
-- original and covering recordings/artists remain separate identities.
CREATE TABLE IF NOT EXISTS music_cover_song_relations (
    cover_relation_id CHAR(36) NOT NULL,
    source_track_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
    covering_recording_id CHAR(36) NOT NULL DEFAULT '',
    original_recording_id CHAR(36) NOT NULL DEFAULT '',
    covering_artist_credit VARCHAR(1024) NOT NULL DEFAULT '',
    covering_artist_ids TEXT NOT NULL,
    original_title VARCHAR(512) NOT NULL,
    original_artist_credit VARCHAR(1024) NOT NULL,
    original_artist_ids TEXT NOT NULL,
    cover_album_title VARCHAR(512) NOT NULL DEFAULT '',
    evidence_json LONGTEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (cover_relation_id),
    KEY idx_cover_relation_track (source_track_id),
    KEY idx_cover_relation_original_recording (original_recording_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Release verification for a cover is a separate explicit decision from
-- approving the cover/original-song relationship itself.
CREATE TABLE IF NOT EXISTS music_cover_song_verifications (
    verification_id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    cover_relation_id CHAR(36) NOT NULL,
    release_id CHAR(36) NOT NULL DEFAULT '',
    decision VARCHAR(32) NOT NULL DEFAULT 'unresolved',
    evidence_json LONGTEXT NOT NULL,
    provenance VARCHAR(32) NOT NULL DEFAULT 'explicit_review',
    verified_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (verification_id),
    KEY idx_cover_verification_relation (cover_relation_id),
    KEY idx_cover_verification_release (release_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

ALTER TABLE music_tracks
    ADD COLUMN cover_relation_id CHAR(36) NOT NULL DEFAULT '' AFTER musicbrainz_artist_ids,
    ADD COLUMN is_cover TINYINT(1) NOT NULL DEFAULT 0 AFTER cover_relation_id,
    ADD COLUMN cover_original_title VARCHAR(512) NOT NULL DEFAULT '' AFTER is_cover,
    ADD COLUMN cover_original_artist_credit VARCHAR(1024) NOT NULL DEFAULT '' AFTER cover_original_title,
    ADD COLUMN cover_original_artist_ids VARCHAR(2048) NOT NULL DEFAULT '' AFTER cover_original_artist_credit,
    ADD COLUMN cover_original_recording_id CHAR(36) NOT NULL DEFAULT '' AFTER cover_original_artist_ids;

ALTER TABLE music_albums
    ADD COLUMN is_cover_collection TINYINT(1) NOT NULL DEFAULT 0 AFTER preferred_name_preference_id;
