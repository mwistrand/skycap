package db

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/mwistrand/skycap/artifactfs"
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
	Summary   sql.NullString // AI-generated recap, populated lazily by /session recap
	CreatedAt time.Time
}

// Artifact represents a generated document (PRD, spec, stories, etc.).
type Artifact struct {
	Directory         artifactfs.Directory
	ID                string
	ProductID         string
	FeatureID         sql.NullString
	Type              string
	Title             string
	FilePath          string
	FileIdentity      string
	Draft             bool
	FileOwned         bool
	SourceOfTruth     bool
	ReviewStatus      string
	ReviewReason      sql.NullString
	ProposedRevision  sql.NullString
	StakeholderUpdate sql.NullString
	GeneratedAt       time.Time
	UpdatedAt         time.Time
}

// SessionSummary is a session with its latest checkpoint metadata for display.
type SessionSummary struct {
	Session
	FeatureName  string // empty if product-level
	MessageCount int    // from latest checkpoint, 0 if none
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

// EvidenceSource is a source of product evidence, such as an interview note
// or support report. FeatureID is NULL for product-level evidence.
type EvidenceSource struct {
	ID          string
	ProductID   string
	FeatureID   sql.NullString
	Reference   string
	SourceDate  sql.NullTime
	UserSegment sql.NullString
	CreatedAt   time.Time
}

// EvidencePassage is an immutable passage retained from an evidence source.
type EvidencePassage struct {
	ID        string
	SourceID  string
	Text      string
	CreatedAt time.Time
}

// EvidenceFinding is a claim extracted from a source passage. OriginalText
// remains unchanged when Text is corrected by the developer.
type EvidenceFinding struct {
	ID           string
	SourceID     string
	PassageID    sql.NullString
	Kind         string
	Text         string
	OriginalText string
	Accepted     bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// EvidenceLink connects a finding to a future-facing assumption or decision.
// Target IDs are intentionally opaque until those records are introduced.
type EvidenceLink struct {
	ID         string
	FindingID  string
	TargetType string
	TargetID   string
	Relation   string
	CreatedAt  time.Time
}

// ResearchPlan records one manual learning activity for a feature.
type ResearchPlan struct {
	ID                   string
	ProductID            string
	FeatureID            string
	Decision             string
	Hypothesis           string
	Method               string
	ParticipantFit       string
	Procedure            string
	ObservablePrediction string
	DecisionRule         string
	Status               string
	ReviewSummary        sql.NullString
	FollowUpAt           sql.NullTime
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// ResearchObservation is a manual result supplied after a research activity.
type ResearchObservation struct {
	ID         string
	PlanID     string
	Text       string
	Source     sql.NullString
	ObservedAt time.Time
	CreatedAt  time.Time
}

// DecisionBrief records the alternatives, rationale, and scope for one feature decision.
type DecisionBrief struct {
	ID              string
	ProductID       string
	FeatureID       string
	DesiredOutcome  string
	UserProblem     string
	DecisionOwner   string
	Status          string
	ChosenOption    sql.NullString
	Rationale       sql.NullString
	ScopeIn         sql.NullString
	ScopeOut        sql.NullString
	ChangeCondition sql.NullString
	ReviewAt        sql.NullTime
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// DecisionAlternative is a candidate solution compared in a decision brief.
type DecisionAlternative struct {
	ID           string
	DecisionID   string
	Name         string
	UserBenefit  string
	StrategicFit string
	Uncertainty  string
	Effort       string
	Dependencies string
	Maintenance  string
	Selected     bool
	CreatedAt    time.Time
}

// OutcomeMeasure preserves the expected result and the guardrail for one feature.
type OutcomeMeasure struct {
	ID                string
	ProductID         string
	FeatureID         string
	Definition        string
	UserSegment       string
	Baseline          string
	Target            string
	ObservationPeriod string
	Source            string
	Owner             string
	Guardrail         string
	ReviewAt          time.Time
	Status            string
	ReviewSummary     sql.NullString
	ReviewedAt        sql.NullTime
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// OutcomeObservation is a dated, manually entered measurement.
type OutcomeObservation struct {
	ID             string
	MeasureID      string
	Value          string
	GuardrailValue string
	Source         sql.NullString
	ObservedAt     time.Time
	CreatedAt      time.Time
}

// NextAction is the single saved consequential action for a feature.
type NextAction struct {
	ID        string
	ProductID string
	FeatureID string
	Action    string
	Owner     string
	ReviewAt  time.Time
	Reason    sql.NullString
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Roadmap is the product strategy context used to order initiatives.
type Roadmap struct {
	ID               string
	ProductID        string
	Vision           string
	TargetSegment    string
	CustomerOutcomes string
	BusinessOutcomes string
	StrategicBets    string
	Constraints      string
	Tradeoffs        string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// RoadmapItem is one developer-estimated initiative in the product roadmap.
type RoadmapItem struct {
	ID           string
	ProductID    string
	Stage        string
	Initiative   string
	Outcome      string
	Rationale    string
	Uncertainty  string
	Dependencies string
	Effort       string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// LaunchReview records readiness, adoption, and communication planning for a feature.
type LaunchReview struct {
	ID              string
	ProductID       string
	FeatureID       string
	Audience        string
	Risk            string
	Benefit         string
	Discovery       string
	Onboarding      string
	Positioning     string
	ReleaseNotes    string
	SupportGuidance string
	FollowUpAt      time.Time
	Status          string
	Summary         sql.NullString
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// LaunchCheck is a manually maintained launch-readiness item.
type LaunchCheck struct {
	ID        string
	ReviewID  string
	Category  string
	Item      string
	Owner     string
	Evidence  sql.NullString
	Status    string
	CreatedAt time.Time
	UpdatedAt time.Time
}
