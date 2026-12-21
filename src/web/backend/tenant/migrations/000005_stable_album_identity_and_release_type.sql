-- Give catalogue albums a stable identity independent of their physical folder.
-- This is required when multiple verified single releases share Artist/Singles.
ALTER TABLE music_albums
    ADD COLUMN catalogue_identity_hash BINARY(32) NULL,
    ADD COLUMN release_type VARCHAR(64) NOT NULL DEFAULT '';

-- Backfill release identity and type from unambiguous historical verification
-- evidence. Ambiguous albums are deliberately left unclassified rather than
-- guessing which of several verified candidates should own the catalogue row.
UPDATE music_albums a
JOIN (
    SELECT album_id,
           MAX(release_id) AS release_id,
           MAX(JSON_UNQUOTE(JSON_EXTRACT(evidence_json, '$.releaseGroupId'))) AS release_group_id,
           MAX(JSON_UNQUOTE(JSON_EXTRACT(evidence_json, '$.releaseType'))) AS release_type
    FROM music_album_release_verifications
    WHERE decision = 'verified' AND evidence_json IS NOT NULL
      AND JSON_VALID(evidence_json)
    GROUP BY album_id
    HAVING COUNT(DISTINCT release_id) = 1
       AND COUNT(DISTINCT JSON_UNQUOTE(JSON_EXTRACT(evidence_json, '$.releaseType'))) = 1
) verified ON verified.album_id = a.album_id
SET a.musicbrainz_release_id = verified.release_id,
    a.musicbrainz_release_group_id = COALESCE(NULLIF(verified.release_group_id, ''), a.musicbrainz_release_group_id),
    a.release_type = CASE
        WHEN LOWER(verified.release_type) LIKE 'single%' THEN 'Single'
        WHEN LOWER(verified.release_type) LIKE 'ep%' THEN 'EP'
        WHEN LOWER(verified.release_type) LIKE 'album%' THEN 'Album'
        ELSE ''
    END;

UPDATE music_albums
SET catalogue_identity_hash = CASE
    WHEN musicbrainz_release_id IS NOT NULL AND musicbrainz_release_id <> ''
        THEN UNHEX(SHA2(CONCAT('musicbrainz-release:', LOWER(musicbrainz_release_id)), 256))
    ELSE path_hash
END;

-- Physical paths are no longer unique album identities: multiple releases
-- intentionally share Artist/Singles. The stable identity remains unique.
ALTER TABLE music_albums
    DROP INDEX uq_music_albums_path_hash,
    MODIFY COLUMN catalogue_identity_hash BINARY(32) NOT NULL,
    ADD UNIQUE KEY uq_music_albums_catalogue_identity (catalogue_identity_hash),
    ADD KEY idx_music_albums_release_type (release_type);
