package db

import (
	"database/sql"
	"encoding/json"
	"time"
)

// Product represents a software product being managed by Skycap.
type Product struct {
	ID             string
	Slug           string
	Name           string
	Description    sql.NullString
	IntakeData     json.RawMessage
	IntakeComplete bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Feature represents a distinct capability within a product.
type Feature struct {
	ID             string
	ProductID      string
	Slug           string
	Name           string
	Description    sql.NullString
	IntakeData     json.RawMessage
	IntakeComplete bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Session represents a conversation session scoped to a product or feature.
type Session struct {
	ID         string
	ProductID  string
	FeatureID  sql.NullString
	Purpose    string
	StartedAt  time.Time
	LastActive time.Time
}

// Checkpoint captures a snapshot of conversation messages within a session.
type Checkpoint struct {
	ID        string
	SessionID string
	Note      sql.NullString
	Messages  json.RawMessage
	CreatedAt time.Time
}

// Artifact represents a generated document (PRD, spec, stories, etc.).
type Artifact struct {
	ID          string
	ProductID   string
	FeatureID   sql.NullString
	Type        string
	Title       string
	FilePath    string
	GeneratedAt time.Time
	UpdatedAt   time.Time
}

// JiraIssue tracks a story that has been pushed to Jira.
type JiraIssue struct {
	ID           string
	ArtifactID   string
	StoryIndex   int
	JiraIssueKey string
	JiraIssueID  string
	PushedAt     time.Time
	LastSynced   sql.NullTime
}
