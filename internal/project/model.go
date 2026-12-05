// Package project defines project and ingest-key domain contracts.
package project

import (
	"errors"
	"time"
)

const (
	PlatformJavaScript          = "javascript"
	PlatformJVMSpring           = "jvm-spring"
	PlatformJVMKtor             = "jvm-ktor"
	PlatformKotlinMultiplatform = "kotlin-multiplatform"
	PlatformScala               = "scala"
	PlatformNestJS              = "nestjs"
	PlatformPython              = "python"
	PlatformPythonDjango        = "python-django"
	PlatformPythonFastAPI       = "python-fastapi"
	PlatformPythonFlask         = "python-flask"
	PlatformGo                  = "go"
	PlatformRuby                = "ruby"
	PlatformRubyRails           = "ruby-rails"
	PlatformPHP                 = "php"
	PlatformPHPLaravel          = "php-laravel"
	PlatformPHPSymfony          = "php-symfony"
	PlatformRust                = "rust"
	PlatformAndroid             = "android"
	PlatformIOS                 = "ios"
	PlatformOther               = "other"

	maxProjectNameLength = 120
	maxRateLimitRPS      = 10_000
	maxRateLimitBurst    = 100_000
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

// Project is a configured application that can receive ingest events.
type Project struct {
	IconEmoji   string
	IconImage   string
	ID          int64
	Slug        string
	Name        string
	Platform    string
	SourceLinks SourceLinks
	// AllowedDomains are the browser origins ingest accepts; empty accepts
	// every origin.
	AllowedDomains []string
	// EventRateLimitPerMinute bounds the events the project accepts across all
	// of its keys; nil means no project-wide limit.
	EventRateLimitPerMinute *int
	CreatedAt               time.Time
}

// Key is the persisted public ingest credential and its admission settings.
// PublicKey remains listable so SDKs can be configured.
type Key struct {
	ID             int64
	ProjectID      int64
	PublicKey      string
	RateLimitRPS   int
	RateLimitBurst int
	RevokedAt      *time.Time
}

// CreateProject is the repository input for a new project.
type CreateProject struct {
	IconEmoji string
	IconImage string
	Slug      string
	Name      string
	Platform  string
}

// UpdateProject is the repository input for editing a project. The slug is
// absent on purpose: it is the project's address in dashboard URLs and in the
// sentry-cli upload paths, so it is fixed at creation.
type UpdateProject struct {
	IconEmoji *string
	IconImage *string
	Name      string
	Platform  string
}

// CreateKey is the repository input for a new ingest key.
type CreateKey struct {
	ProjectID      int64
	PublicKey      string
	RateLimitRPS   int
	RateLimitBurst int
}
