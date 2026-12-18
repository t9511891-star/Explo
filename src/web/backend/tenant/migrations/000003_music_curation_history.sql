CREATE TABLE IF NOT EXISTS music_deleted_tracks (
    deletion_id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    title VARCHAR(512) NOT NULL,
    artist VARCHAR(1024) NOT NULL DEFAULT '',
    deleted_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at DATETIME NOT NULL,
    PRIMARY KEY (deletion_id),
    KEY idx_music_deleted_tracks_expires (expires_at),
    KEY idx_music_deleted_tracks_deleted (deleted_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
