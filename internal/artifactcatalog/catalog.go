// Package artifactcatalog defines the project artifact inventory.
package artifactcatalog

import (
	"context"
	"errors"
	"time"
)

type Type string

const (
	SourceMap       Type = "source_map"
	ProguardMapping Type = "proguard_mapping"
	NativeDebugFile Type = "native_debug_file"
)

var (
	ErrInvalidCursor = errors.New("invalid artifact catalog cursor")
	ErrNotFound      = errors.New("artifact not found")
)

func (t Type) Valid() bool {
	return t == SourceMap || t == ProguardMapping || t == NativeDebugFile
}

type SourceMapReference struct {
	Release       string `json:"release"`
	GeneratedPath string `json:"generated_path"`
	DebugID       string `json:"debug_id"`
}

type NativeReference struct {
	DebugID string `json:"debug_id"`
	CPUName string `json:"cpu_name"`
}

// Artifact is one stored file. Releases are the ones a source map was uploaded
// for, or whose crashes used a mapping or a native debug file.
type Artifact struct {
	Type              Type
	ID                int64
	Releases          []string
	ContentSHA256     string
	MappingUUID       string
	SizeBytes         int64
	UploadedAt        time.Time
	LastUsedAt        *time.Time
	SourceMapRefs     []SourceMapReference
	NativeDebugIDRefs []NativeReference
}

type ListOptions struct {
	Type   Type
	Limit  int
	Cursor string
}

type Page struct {
	Artifacts  []Artifact
	NextCursor string
}

type Repository interface {
	List(context.Context, int64, ListOptions) (Page, error)
	// Delete removes one artifact of the project and returns the debug ids it
	// was stored under, or ErrNotFound when the project holds no such artifact.
	Delete(ctx context.Context, projectID int64, artifactType Type, id int64) (debugIDs []string, err error)
}
