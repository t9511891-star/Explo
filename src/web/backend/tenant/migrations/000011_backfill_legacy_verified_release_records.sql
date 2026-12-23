-- Backfill every legacy verified decision, including old rows whose evidence
-- payload is absent or malformed. Such entries remain unresolved in the repair
-- queue rather than silently disappearing during a later reindex.
INSERT IGNORE INTO music_verified_album_releases
    (source_album_id, release_id, release_group_id, release_title,
     release_artist_credit, release_date, release_status, release_type,
     evidence_json, provenance, metadata_version, verified_at)
SELECT v.album_id, v.release_id,
       CASE WHEN JSON_VALID(v.evidence_json)
            THEN COALESCE(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(v.evidence_json, '$.releaseGroupId')), 'null'), '')
            ELSE '' END,
       v.release_title, v.release_artist_credit, v.release_date,
       CASE WHEN JSON_VALID(v.evidence_json)
            THEN COALESCE(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(v.evidence_json, '$.releaseStatus')), 'null'), '')
            ELSE '' END,
       CASE WHEN JSON_VALID(v.evidence_json)
            THEN COALESCE(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(v.evidence_json, '$.releaseType')), 'null'), '')
            ELSE '' END,
       CASE WHEN JSON_VALID(v.evidence_json) THEN v.evidence_json
            ELSE JSON_OBJECT('albumId', v.album_id, 'releaseId', v.release_id,
                 'releaseTitle', v.release_title, 'releaseArtistCredit', v.release_artist_credit,
                 'releaseDate', v.release_date, 'tracks', JSON_ARRAY(), 'localTrackCount', 0)
            END,
       'legacy_database', 1, v.reviewed_at
FROM music_album_release_verifications v
WHERE v.decision = 'verified';
