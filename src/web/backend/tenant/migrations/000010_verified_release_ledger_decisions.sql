-- Retain rejected historical verification records without exposing them as
-- active verified-release repair work.
ALTER TABLE music_verified_album_releases
    ADD COLUMN decision ENUM('verified','rejected') NOT NULL DEFAULT 'verified' AFTER release_id;
