-- Durable preferred album display names and artwork selections.
-- preference_id is intended to be embedded in every affected track as
-- EXPLO_PREFERRED_ALBUM_ID so catalogue rebuilds can recover the same choice.
CREATE TABLE IF NOT EXISTS music_album_name_preferences (
    preference_id CHAR(36) NOT NULL,
    musicbrainz_release_id CHAR(36) NOT NULL DEFAULT '',
    canonical_album_title VARCHAR(512) NOT NULL DEFAULT '',
    canonical_album_artist_credit VARCHAR(1024) NOT NULL DEFAULT '',
    preferred_name VARCHAR(512) NOT NULL,
    artwork_source VARCHAR(32) NOT NULL DEFAULT '',
    artwork_reference VARCHAR(2048) NOT NULL DEFAULT '',
    artwork_sha256 CHAR(64) NOT NULL DEFAULT '',
    artwork_relative_path VARCHAR(1024) NOT NULL DEFAULT '',
    evidence_json LONGTEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (preference_id),
    KEY idx_album_name_preference_release (musicbrainz_release_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

ALTER TABLE music_albums
    ADD COLUMN preferred_name_preference_id CHAR(36) NOT NULL DEFAULT '' AFTER musicbrainz_album_artist_id;
