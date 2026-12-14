CREATE TABLE IF NOT EXISTS music_artists (
    artist_id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    name VARCHAR(512) NOT NULL,
    normalized_name VARCHAR(512) NOT NULL,
    sort_name VARCHAR(512) NOT NULL DEFAULT '',
    musicbrainz_artist_id CHAR(36) NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (artist_id),
    KEY idx_music_artists_normalized_name (normalized_name),
    UNIQUE KEY uq_music_artists_musicbrainz_id (musicbrainz_artist_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS music_albums (
    album_id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    title VARCHAR(512) NOT NULL,
    normalized_title VARCHAR(512) NOT NULL,
    album_artist_id BIGINT UNSIGNED NULL,
    album_artist_credit VARCHAR(1024) NOT NULL DEFAULT '',
    musicbrainz_release_id CHAR(36) NULL,
    musicbrainz_release_group_id CHAR(36) NULL,
    release_year SMALLINT UNSIGNED NULL,
    relative_path VARCHAR(1024) NOT NULL,
    path_hash BINARY(32) NOT NULL,
    cover_path VARCHAR(1024) NOT NULL DEFAULT '',
    curated BOOLEAN NOT NULL DEFAULT FALSE,
    is_missing BOOLEAN NOT NULL DEFAULT FALSE,
    last_seen_scan_id BIGINT UNSIGNED NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (album_id),
    UNIQUE KEY uq_music_albums_path_hash (path_hash),
    KEY idx_music_albums_title (normalized_title),
    KEY idx_music_albums_artist (album_artist_id),
    KEY idx_music_albums_release_id (musicbrainz_release_id),
    CONSTRAINT fk_music_albums_artist FOREIGN KEY (album_artist_id)
        REFERENCES music_artists (artist_id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS music_tracks (
    track_id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    title VARCHAR(512) NOT NULL,
    normalized_title VARCHAR(512) NOT NULL,
    album_id BIGINT UNSIGNED NULL,
    main_artist_id BIGINT UNSIGNED NULL,
    artist_credit VARCHAR(1024) NOT NULL DEFAULT '',
    relative_path VARCHAR(1024) NOT NULL,
    path_hash BINARY(32) NOT NULL,
    file_hash BINARY(32) NULL,
    file_size BIGINT UNSIGNED NOT NULL DEFAULT 0,
    file_modified_at DATETIME(6) NULL,
    duration_ms BIGINT UNSIGNED NOT NULL DEFAULT 0,
    track_number SMALLINT UNSIGNED NULL,
    disc_number SMALLINT UNSIGNED NULL,
    bpm SMALLINT UNSIGNED NULL,
    replaygain_track_gain DECIMAL(8,3) NULL,
    replaygain_track_peak DECIMAL(12,8) NULL,
    replaygain_album_gain DECIMAL(8,3) NULL,
    replaygain_album_peak DECIMAL(12,8) NULL,
    musicbrainz_recording_id CHAR(36) NULL,
    musicbrainz_track_id CHAR(36) NULL,
    curated BOOLEAN NOT NULL DEFAULT FALSE,
    is_missing BOOLEAN NOT NULL DEFAULT FALSE,
    last_seen_scan_id BIGINT UNSIGNED NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (track_id),
    UNIQUE KEY uq_music_tracks_path_hash (path_hash),
    KEY idx_music_tracks_file_hash (file_hash),
    KEY idx_music_tracks_title (normalized_title),
    KEY idx_music_tracks_album (album_id),
    KEY idx_music_tracks_main_artist (main_artist_id),
    KEY idx_music_tracks_recording_id (musicbrainz_recording_id),
    KEY idx_music_tracks_track_id (musicbrainz_track_id),
    KEY idx_music_tracks_curated (curated),
    CONSTRAINT fk_music_tracks_album FOREIGN KEY (album_id)
        REFERENCES music_albums (album_id) ON DELETE SET NULL,
    CONSTRAINT fk_music_tracks_main_artist FOREIGN KEY (main_artist_id)
        REFERENCES music_artists (artist_id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS music_track_artists (
    track_id BIGINT UNSIGNED NOT NULL,
    artist_id BIGINT UNSIGNED NOT NULL,
    artist_role ENUM('primary', 'featured', 'contributor') NOT NULL DEFAULT 'contributor',
    position SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    PRIMARY KEY (track_id, position),
    KEY idx_music_track_artists_artist (artist_id),
    CONSTRAINT fk_music_track_artists_track FOREIGN KEY (track_id)
        REFERENCES music_tracks (track_id) ON DELETE CASCADE,
    CONSTRAINT fk_music_track_artists_artist FOREIGN KEY (artist_id)
        REFERENCES music_artists (artist_id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS music_album_artists (
    album_id BIGINT UNSIGNED NOT NULL,
    artist_id BIGINT UNSIGNED NOT NULL,
    artist_role ENUM('primary', 'featured', 'contributor') NOT NULL DEFAULT 'contributor',
    position SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    PRIMARY KEY (album_id, position),
    KEY idx_music_album_artists_artist (artist_id),
    CONSTRAINT fk_music_album_artists_album FOREIGN KEY (album_id)
        REFERENCES music_albums (album_id) ON DELETE CASCADE,
    CONSTRAINT fk_music_album_artists_artist FOREIGN KEY (artist_id)
        REFERENCES music_artists (artist_id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS music_playlists (
    playlist_id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    name VARCHAR(512) NOT NULL,
    source VARCHAR(64) NOT NULL DEFAULT 'explo',
    source_id VARCHAR(512) NOT NULL DEFAULT '',
    description TEXT NULL,
    cover_path VARCHAR(1024) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (playlist_id),
    UNIQUE KEY uq_music_playlists_source (source, source_id),
    KEY idx_music_playlists_name (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS music_playlist_tracks (
    playlist_id BIGINT UNSIGNED NOT NULL,
    track_id BIGINT UNSIGNED NOT NULL,
    position INT UNSIGNED NOT NULL,
    PRIMARY KEY (playlist_id, position),
    KEY idx_music_playlist_tracks_track (track_id),
    CONSTRAINT fk_music_playlist_tracks_playlist FOREIGN KEY (playlist_id)
        REFERENCES music_playlists (playlist_id) ON DELETE CASCADE,
    CONSTRAINT fk_music_playlist_tracks_track FOREIGN KEY (track_id)
        REFERENCES music_tracks (track_id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS music_catalog_scans (
    scan_id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    status ENUM('queued', 'running', 'completed', 'failed') NOT NULL DEFAULT 'queued',
    total_files INT UNSIGNED NOT NULL DEFAULT 0,
    processed_files INT UNSIGNED NOT NULL DEFAULT 0,
    last_error TEXT NULL,
    started_at DATETIME NULL,
    completed_at DATETIME NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (scan_id),
    KEY idx_music_catalog_scans_status (status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
