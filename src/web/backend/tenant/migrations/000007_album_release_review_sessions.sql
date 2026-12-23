-- Short-lived, tenant-local snapshots of server-fetched MusicBrainz release evidence.
-- Confirmation consumes one token and never needs to repeat the upstream lookup.
CREATE TABLE IF NOT EXISTS music_album_release_review_sessions (
    review_token CHAR(64) NOT NULL,
    album_id BIGINT UNSIGNED NOT NULL,
    release_id CHAR(36) NOT NULL,
    evidence_json LONGTEXT NOT NULL,
    expires_at DATETIME NOT NULL,
    PRIMARY KEY (review_token),
    KEY idx_album_release_review_sessions_expiry (expires_at),
    KEY idx_album_release_review_sessions_album (album_id, release_id),
    CONSTRAINT fk_album_release_review_sessions_album
        FOREIGN KEY (album_id) REFERENCES music_albums(album_id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
