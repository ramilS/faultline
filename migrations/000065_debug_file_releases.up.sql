-- An upload of a mapping or a dSYM does not say which release it was built for.
-- The crashes that use the file do, so each use records its release here.
CREATE TABLE proguard_mapping_releases (
    mapping_id   bigint NOT NULL REFERENCES proguard_mappings(id) ON DELETE CASCADE,
    release      text NOT NULL,
    last_used_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (mapping_id, release)
);

CREATE TABLE native_debug_file_releases (
    blob_id      bigint NOT NULL REFERENCES native_debug_file_blobs(id) ON DELETE CASCADE,
    release      text NOT NULL,
    last_used_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (blob_id, release)
);
