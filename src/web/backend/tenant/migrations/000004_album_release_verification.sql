CREATE TABLE IF NOT EXISTS music_album_release_verifications (
    album_id BIGINT UNSIGNED NOT NULL,
    release_id CHAR(36) NOT NULL,
    decision ENUM('verified','rejected') NOT NULL,
    release_title VARCHAR(512) NOT NULL DEFAULT '',
    release_artist_credit VARCHAR(1024) NOT NULL DEFAULT '',
    release_date VARCHAR(32) NOT NULL DEFAULT '',
    release_track_count INT UNSIGNED NOT NULL DEFAULT 0,
    matched_track_count INT UNSIGNED NOT NULL DEFAULT 0,
    evidence_json LONGTEXT NULL,
    reviewed_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (album_id, release_id),
    KEY idx_album_release_verification_release (release_id),
    CONSTRAINT fk_album_release_verification_album
        FOREIGN KEY (album_id) REFERENCES music_albums(album_id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
