package postgres

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/polundra/internal/artifactcatalog"
)

// maxReleasesPerDebugFile bounds the releases listed for one mapping or native
// debug file: a crash names its release itself, so anyone holding the DSN can
// add more.
const maxReleasesPerDebugFile = 20

type artifactCatalogRepository struct{ pool *pgxpool.Pool }

var _ artifactcatalog.Repository = (*artifactCatalogRepository)(nil)

func NewArtifactCatalogRepository(pool *pgxpool.Pool) artifactcatalog.Repository {
	return &artifactCatalogRepository{pool: pool}
}

type artifactCursor struct {
	UploadedAt time.Time            `json:"uploaded_at"`
	Type       artifactcatalog.Type `json:"type"`
	ID         int64                `json:"id"`
}

func encodeArtifactCursor(cursor artifactCursor) string {
	encoded, _ := json.Marshal(cursor)
	return base64.RawURLEncoding.EncodeToString(encoded)
}

func decodeArtifactCursor(value string) (artifactCursor, error) {
	var cursor artifactCursor
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || json.Unmarshal(decoded, &cursor) != nil || cursor.UploadedAt.IsZero() || !cursor.Type.Valid() || cursor.ID <= 0 {
		return artifactCursor{}, artifactcatalog.ErrInvalidCursor
	}
	return cursor, nil
}

func (repository *artifactCatalogRepository) List(ctx context.Context, projectID int64, options artifactcatalog.ListOptions) (artifactcatalog.Page, error) {
	limit := options.Limit
	if limit <= 0 {
		limit = 50
	}
	var cursor artifactCursor
	if options.Cursor != "" {
		var err error
		cursor, err = decodeArtifactCursor(options.Cursor)
		if err != nil {
			return artifactcatalog.Page{}, err
		}
	}
	rows, err := repository.pool.Query(ctx, `
		WITH inventory AS (
			SELECT 'source_map'::text AS artifact_type, b.id, encode(b.content_sha256, 'hex') AS content_sha256,
			       NULL::text AS mapping_uuid, b.uncompressed_bytes AS size_bytes, b.created_at AS uploaded_at,
			       NULL::timestamptz AS last_used_at,
			       coalesce(array_agg(DISTINCT rel.version) FILTER (WHERE rel.version IS NOT NULL), '{}') AS releases,
			       jsonb_agg(jsonb_build_object('release', coalesce(rel.version, ''), 'generated_path', coalesce(r.generated_path, ''), 'debug_id', coalesce(r.debug_id::text, '')) ORDER BY r.id) AS refs
			FROM source_map_blobs b
			JOIN source_map_refs r ON r.project_id = b.project_id AND r.blob_id = b.id
			LEFT JOIN releases rel ON rel.id = r.release_id AND rel.project_id = b.project_id
			WHERE b.project_id = $1
			GROUP BY b.id
			UNION ALL
			SELECT 'proguard_mapping', m.id, encode(m.content_sha256, 'hex'), m.mapping_uuid::text,
			       m.uncompressed_bytes, m.uploaded_at, m.last_used_at,
			       ARRAY(SELECT u.release FROM proguard_mapping_releases u WHERE u.mapping_id = m.id
			             ORDER BY u.last_used_at DESC, u.release LIMIT $7),
			       '[]'::jsonb
			FROM proguard_mappings m WHERE m.project_id = $1
			UNION ALL
			SELECT 'native_debug_file', b.id, encode(b.content_sha256, 'hex'), NULL::text,
			       b.uncompressed_bytes, b.created_at, b.last_used_at,
			       ARRAY(SELECT u.release FROM native_debug_file_releases u WHERE u.blob_id = b.id
			             ORDER BY u.last_used_at DESC, u.release LIMIT $7),
			       jsonb_agg(jsonb_build_object('debug_id', r.debug_id::text, 'cpu_name', r.cpu_name) ORDER BY r.id)
			FROM native_debug_file_blobs b
			JOIN native_debug_file_refs r ON r.project_id = b.project_id AND r.blob_id = b.id
			WHERE b.project_id = $1
			GROUP BY b.id
		)
		SELECT artifact_type, id, content_sha256, mapping_uuid, size_bytes, uploaded_at, last_used_at, releases, refs
		FROM inventory
		WHERE ($2 = '' OR artifact_type = $2)
		  AND ($3::timestamptz IS NULL OR (uploaded_at, artifact_type, id) < ($3, $4, $5))
		ORDER BY uploaded_at DESC, artifact_type DESC, id DESC
		LIMIT $6
	`, projectID, string(options.Type), nullableCursorTime(cursor), string(cursor.Type), cursor.ID, limit+1, maxReleasesPerDebugFile)
	if err != nil {
		return artifactcatalog.Page{}, fmt.Errorf("list artifact catalog: %w", err)
	}
	defer rows.Close()

	artifacts := make([]artifactcatalog.Artifact, 0, limit+1)
	for rows.Next() {
		var artifact artifactcatalog.Artifact
		var mappingUUID *string
		var refs []byte
		if err := rows.Scan(&artifact.Type, &artifact.ID, &artifact.ContentSHA256, &mappingUUID, &artifact.SizeBytes, &artifact.UploadedAt, &artifact.LastUsedAt, &artifact.Releases, &refs); err != nil {
			return artifactcatalog.Page{}, fmt.Errorf("scan artifact catalog: %w", err)
		}
		if mappingUUID != nil {
			artifact.MappingUUID = *mappingUUID
		}
		artifact.UploadedAt = artifact.UploadedAt.UTC()
		if artifact.LastUsedAt != nil {
			value := artifact.LastUsedAt.UTC()
			artifact.LastUsedAt = &value
		}
		switch artifact.Type {
		case artifactcatalog.SourceMap:
			if err := json.Unmarshal(refs, &artifact.SourceMapRefs); err != nil {
				return artifactcatalog.Page{}, fmt.Errorf("decode source map references: %w", err)
			}
		case artifactcatalog.NativeDebugFile:
			if err := json.Unmarshal(refs, &artifact.NativeDebugIDRefs); err != nil {
				return artifactcatalog.Page{}, fmt.Errorf("decode native references: %w", err)
			}
		case artifactcatalog.ProguardMapping:
		}
		artifacts = append(artifacts, artifact)
	}
	if err := rows.Err(); err != nil {
		return artifactcatalog.Page{}, fmt.Errorf("list artifact catalog rows: %w", err)
	}
	page := artifactcatalog.Page{Artifacts: artifacts}
	if len(artifacts) > limit {
		last := artifacts[limit-1]
		page.Artifacts = artifacts[:limit]
		page.NextCursor = encodeArtifactCursor(artifactCursor{UploadedAt: last.UploadedAt, Type: last.Type, ID: last.ID})
	}
	return page, nil
}

// Each statement deletes one artifact with its references (ON DELETE CASCADE)
// and returns the debug ids it was stored under. The subquery reads the
// references as they were before the delete.
const (
	deleteSourceMap = `
		DELETE FROM source_map_blobs b WHERE b.project_id = $1 AND b.id = $2
		RETURNING ARRAY(SELECT r.debug_id::text FROM source_map_refs r WHERE r.blob_id = b.id AND r.debug_id IS NOT NULL)`
	deleteProguardMapping = `
		DELETE FROM proguard_mappings m WHERE m.project_id = $1 AND m.id = $2
		RETURNING ARRAY[m.mapping_uuid::text]`
	deleteNativeDebugFile = `
		DELETE FROM native_debug_file_blobs b WHERE b.project_id = $1 AND b.id = $2
		RETURNING ARRAY(SELECT r.debug_id::text FROM native_debug_file_refs r WHERE r.blob_id = b.id)`
)

func deleteStatement(artifactType artifactcatalog.Type) (string, bool) {
	switch artifactType {
	case artifactcatalog.SourceMap:
		return deleteSourceMap, true
	case artifactcatalog.ProguardMapping:
		return deleteProguardMapping, true
	case artifactcatalog.NativeDebugFile:
		return deleteNativeDebugFile, true
	default:
		return "", false
	}
}

// Delete takes the lock uploads take: an upload moving a source-map reference
// between blobs holds the rows this delete cascades to.
func (repository *artifactCatalogRepository) Delete(ctx context.Context, projectID int64, artifactType artifactcatalog.Type, id int64) ([]string, error) {
	statement, ok := deleteStatement(artifactType)
	if !ok {
		return nil, fmt.Errorf("delete artifact of type %q: %w", artifactType, artifactcatalog.ErrNotFound)
	}
	tx, err := repository.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin artifact delete: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := (artifactLimits{}).lock(ctx, tx, projectID); err != nil {
		return nil, err
	}
	var debugIDs []string
	err = tx.QueryRow(ctx, statement, projectID, id).Scan(&debugIDs)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("delete artifact: %w", artifactcatalog.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("delete artifact: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit artifact delete: %w", err)
	}
	return debugIDs, nil
}

func nullableCursorTime(cursor artifactCursor) any {
	if cursor.UploadedAt.IsZero() {
		return nil
	}
	return cursor.UploadedAt
}
