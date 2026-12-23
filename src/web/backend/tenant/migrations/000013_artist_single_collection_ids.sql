-- Stable fallback IDs for artists without a MusicBrainz artist UUID.
CREATE TABLE IF NOT EXISTS music_artist_single_collection_ids (
    artist_id BIGINT UNSIGNED NOT NULL,
    collection_id VARCHAR(96) NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (artist_id),
    UNIQUE KEY uq_music_artist_single_collection_id (collection_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
