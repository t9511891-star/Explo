-- Durable, tenant-local record of explicitly verified releases.
-- Deliberately has no foreign key to music_albums: catalogue album rows are
-- rebuilt during reindex, while verification decisions must survive that rebuild.
CREATE TABLE IF NOT EXISTS music_verified_album_releases (
    verification_id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    source_album_id BIGINT UNSIGNED NOT NULL,
    release_id CHAR(36) NOT NULL,
    release_group_id CHAR(36) NOT NULL DEFAULT '',
    release_title VARCHAR(512) NOT NULL DEFAULT '',
    release_artist_credit VARCHAR(1024) NOT NULL DEFAULT '',
    release_date VARCHAR(32) NOT NULL DEFAULT '',
    release_status VARCHAR(64) NOT NULL DEFAULT '',
    release_type VARCHAR(128) NOT NULL DEFAULT '',
    evidence_json LONGTEXT NOT NULL,
    provenance VARCHAR(32) NOT NULL DEFAULT 'explicit_review',
    metadata_version SMALLINT UNSIGNED NOT NULL DEFAULT 1,
    verified_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (verification_id),
    UNIQUE KEY uq_verified_album_release_source (source_album_id, release_id),
    KEY idx_verified_album_release_id (release_id),
    KEY idx_verified_album_release_group (release_group_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Import decisions made by older Explo versions before reindex can discard
-- their album rows. The complete historical evidence is retained verbatim.
INSERT IGNORE INTO music_verified_album_releases
    (source_album_id, release_id, release_group_id, release_title,
     release_artist_credit, release_date, release_status, release_type,
     evidence_json, provenance, verified_at)
SELECT v.album_id, v.release_id,
       COALESCE(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(v.evidence_json, '$.releaseGroupId')), 'null'), ''),
       v.release_title, v.release_artist_credit, v.release_date,
       COALESCE(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(v.evidence_json, '$.releaseStatus')), 'null'), ''),
       COALESCE(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(v.evidence_json, '$.releaseType')), 'null'), ''),
       v.evidence_json, 'legacy_database', v.reviewed_at
FROM music_album_release_verifications v
WHERE v.decision = 'verified'
  AND v.evidence_json IS NOT NULL
  AND JSON_VALID(v.evidence_json);
