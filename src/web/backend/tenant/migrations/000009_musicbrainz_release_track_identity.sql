-- Persist the MusicBrainz release-track (medium track) identity separately
-- from the recording ID used by scrobblers.
ALTER TABLE music_tracks
    ADD COLUMN musicbrainz_release_track_id CHAR(36) NULL,
    ADD KEY idx_music_tracks_release_track_id (musicbrainz_release_track_id);
