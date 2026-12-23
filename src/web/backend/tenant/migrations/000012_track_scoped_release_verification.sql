-- Track-scoped release review sessions and durable verification identities for
-- standalone singles. A single is a track, not a synthetic catalogue album.
ALTER TABLE music_album_release_review_sessions
    DROP FOREIGN KEY fk_album_release_review_sessions_album,
    MODIFY COLUMN album_id BIGINT UNSIGNED NULL,
    ADD COLUMN track_id BIGINT UNSIGNED NULL AFTER album_id,
    ADD KEY idx_track_release_review_sessions_track (track_id);

ALTER TABLE music_verified_album_releases
    DROP INDEX uq_verified_album_release_source,
    ADD COLUMN source_track_id BIGINT UNSIGNED NOT NULL DEFAULT 0 AFTER source_album_id,
    ADD UNIQUE KEY uq_verified_release_source_scope (source_album_id, source_track_id, release_id),
    ADD KEY idx_verified_release_source_track (source_track_id);
