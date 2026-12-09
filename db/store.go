package db

import (
	"context"
	"encoding/json"
	"time"

	"github.com/mwistrand/skycap/artifactfs"
)

// Store defines all data access operations. Implementations must be safe for
// concurrent use from a single goroutine (Skycap is single-threaded).
type Store interface {
	// ListInputHistory returns the last InputHistoryLimit submissions, oldest first.
	ListInputHistory(ctx context.Context) ([]string, error)
	// RecordInputHistory appends nonempty input and discards entries beyond InputHistoryLimit.
	// It fails quickly when a connection or write lock is unavailable.
	RecordInputHistory(ctx context.Context, text string) error

	DocumentHistory(ctx context.Context, id string) ([]DocumentRevision, error)
	DocumentWork(ctx context.Context, id string) (DocumentWork, error)
	SaveDocumentWork(ctx context.Context, id string, work DocumentWork) error
	SaveDocumentRevision(ctx context.Context, id string, base int, content, summary string, inputs ...DocumentInput) error
	UpdateDocumentFile(ctx context.Context, id, identity string) error

	// CreateProduct inserts a new product with the given slug, name, and description.
	CreateProduct(ctx context.Context, slug, name, description string) (*Product, error)
	// GetProduct returns the product with the given slug, or (nil, nil) if not found.
	GetProduct(ctx context.Context, slug string) (*Product, error)
	// ListProducts returns all products ordered by creation time.
	ListProducts(ctx context.Context) ([]Product, error)
	// UpdateProductIntake sets the intake data and completion status for a product.
	UpdateProductIntake(ctx context.Context, slug string, data json.RawMessage, complete bool) error

	// CreateFeature inserts a new feature under the given product.
	CreateFeature(ctx context.Context, productID, slug, name, description string) (*Feature, error)
	// GetFeature returns the feature matching productID and slug, or (nil, nil) if not found.
	GetFeature(ctx context.Context, productID, slug string) (*Feature, error)
	// ListFeatures returns all features for a product ordered by creation time.
	ListFeatures(ctx context.Context, productID string) ([]Feature, error)
	// UpdateFeatureIntake sets the intake data and completion status for a feature.
	UpdateFeatureIntake(ctx context.Context, id string, data json.RawMessage, complete bool) error

	// CreateSession starts a new session for a product, optionally scoped to a feature.
	CreateSession(ctx context.Context, productID string, featureID *string, purpose string) (*Session, error)
	// ListSessions returns sessions for a product, optionally filtered by feature.
	ListSessions(ctx context.Context, productID string, featureID *string) ([]Session, error)
	// SaveCheckpoint persists a conversation checkpoint within a session.
	SaveCheckpoint(ctx context.Context, sessionID string, note string, messages json.RawMessage) (*Checkpoint, error)
	// GetLatestCheckpoint returns the most recent checkpoint for a session, or (nil, nil) if none.
	GetLatestCheckpoint(ctx context.Context, sessionID string) (*Checkpoint, error)
	// ListSessionsWithSummary returns all sessions for a product with checkpoint metadata.
	ListSessionsWithSummary(ctx context.Context, productID string) ([]SessionSummary, error)
	// DeleteSession removes a session and all its checkpoints.
	DeleteSession(ctx context.Context, sessionID string) error
	// UpdateCheckpointSummary sets the cached AI summary for a checkpoint.
	UpdateCheckpointSummary(ctx context.Context, checkpointID, summary string) error

	// RecordArtifact records a generated artifact for a product, optionally scoped to a feature.
	// The optional draft flag marks an artifact as non-final.
	RecordArtifact(ctx context.Context, productID string, featureID *string, artifactType, title, filePath string, draft ...bool) (*Artifact, error)
	// RecordGeneratedArtifact records the directory used for generation and reset.
	RecordGeneratedArtifact(ctx context.Context, productID string, featureID *string, artifactType, title string, file artifactfs.File, draft bool) (*Artifact, error)
	// ListGeneratedFiles returns removable files for a reset scope. Empty IDs match all.
	ListGeneratedFiles(ctx context.Context, productID, featureID string) ([]artifactfs.File, error)
	// RecordExternalArtifact registers a human-owned document without taking file ownership.
	RecordExternalArtifact(ctx context.Context, productID string, featureID *string, artifactType, title, filePath string) (*Artifact, error)
	// ListArtifacts returns artifacts for a product, optionally filtered by feature.
	ListArtifacts(ctx context.Context, productID string, featureID *string) ([]Artifact, error)
	// DeleteArtifact removes a document, its revisions and linked conversation, returning files safe to remove.
	DeleteArtifact(ctx context.Context, productID, artifactID string) ([]artifactfs.File, error)

	// DeleteProduct removes a product and all related data (features, sessions, checkpoints, artifacts).
	DeleteProduct(ctx context.Context, slug string) error
	// DeleteFeature removes a feature and all related data (sessions, checkpoints, artifacts).
	DeleteFeature(ctx context.Context, productID, slug string) error
	// DeleteAll removes all data from the database.
	DeleteAll(ctx context.Context) error
	// ListProductArtifactFiles returns file paths for Skycap-owned artifacts under a product.
	ListProductArtifactFiles(ctx context.Context, productID string) ([]string, error)
	// ListFeatureArtifactFiles returns file paths for Skycap-owned artifacts under a feature.
	ListFeatureArtifactFiles(ctx context.Context, featureID string) ([]string, error)
	// ListAllArtifactFiles returns file paths for Skycap-owned artifacts in the database.
	ListAllArtifactFiles(ctx context.Context) ([]string, error)

	// RecordJiraIssue records a pushed Jira issue for a story in an artifact.
	RecordJiraIssue(ctx context.Context, artifactID string, storyIndex int, issueKey, issueID string) error
	// GetJiraIssues returns all tracked Jira issues for an artifact.
	GetJiraIssues(ctx context.Context, artifactID string) ([]JiraIssue, error)
	// UpdateJiraSync updates the last_synced timestamp for a Jira issue.
	UpdateJiraSync(ctx context.Context, issueID string) error
	// GetArtifactByType returns a specific artifact by product, feature, and type.
	GetArtifactByType(ctx context.Context, productID string, featureID *string, artifactType string) (*Artifact, error)
	GetCheckoutStories(ctx context.Context, productID, featureID, projectDir string) (*Artifact, error)
	// SetArtifactSourceOfTruth marks one artifact as the authoritative source in its scope.
	SetArtifactSourceOfTruth(ctx context.Context, productID, artifactID string) error
	// SetArtifactReview records a proposed revision without changing the artifact file.
	SetArtifactReview(ctx context.Context, productID, artifactID, proposal string) error
	// ResolveArtifactReview marks an artifact's current review as handled.
	ResolveArtifactReview(ctx context.Context, productID, artifactID string) error
	// SetArtifactStakeholderUpdate saves a draft update without changing the artifact file.
	SetArtifactStakeholderUpdate(ctx context.Context, productID, artifactID, update string) error

	// CreateEvidenceSource records a product- or feature-level evidence source.
	CreateEvidenceSource(ctx context.Context, productID string, featureID *string, reference string, sourceDate *time.Time, userSegment string) (*EvidenceSource, error)
	// ListEvidenceSources returns sources for a product, optionally filtered by feature.
	ListEvidenceSources(ctx context.Context, productID string, featureID *string) ([]EvidenceSource, error)
	// RecordEvidencePassage stores an immutable passage from a source.
	RecordEvidencePassage(ctx context.Context, sourceID, text string) (*EvidencePassage, error)
	// ListEvidencePassages returns the original passages for a source.
	ListEvidencePassages(ctx context.Context, sourceID string) ([]EvidencePassage, error)
	// RecordEvidenceFinding stores an extracted quotation, observation, or inference.
	RecordEvidenceFinding(ctx context.Context, sourceID string, passageID *string, kind, text string, accepted bool) (*EvidenceFinding, error)
	// ListEvidenceFindings returns findings for a product, optionally filtered by feature.
	ListEvidenceFindings(ctx context.Context, productID string, featureID *string) ([]EvidenceFinding, error)
	// UpdateEvidenceFinding corrects a finding without changing its original text.
	UpdateEvidenceFinding(ctx context.Context, id, text string, accepted bool) error
	// DeleteEvidenceFinding discards an extracted finding while preserving its source passage.
	DeleteEvidenceFinding(ctx context.Context, id string) error
	// LinkEvidenceFinding links a finding to an assumption or decision.
	LinkEvidenceFinding(ctx context.Context, findingID, targetType, targetID, relation string) (*EvidenceLink, error)
	// ListEvidenceLinks returns all links for a finding.
	ListEvidenceLinks(ctx context.Context, findingID string) ([]EvidenceLink, error)

	// CreateResearchPlan saves a feature-scoped research activity.
	CreateResearchPlan(ctx context.Context, productID, featureID, decision, hypothesis, method, participantFit, procedure, prediction, decisionRule string, followUpAt *time.Time) (*ResearchPlan, error)
	// GetLatestResearchPlan returns the most recently created plan for a feature.
	GetLatestResearchPlan(ctx context.Context, featureID string) (*ResearchPlan, error)
	// GetResearchPlan returns a plan by ID.
	GetResearchPlan(ctx context.Context, planID string) (*ResearchPlan, error)
	// ListResearchPlans returns all plans for a feature, newest first.
	ListResearchPlans(ctx context.Context, featureID string) ([]ResearchPlan, error)
	// ListResearchObservations returns observations in entry order.
	ListResearchObservations(ctx context.Context, planID string) ([]ResearchObservation, error)
	// RecordResearchObservation appends a manual observation and opens a planned review.
	RecordResearchObservation(ctx context.Context, planID, text, source string, observedAt time.Time) (*ResearchObservation, error)
	// ReviewResearchPlan records the developer's manual comparison to the prediction.
	ReviewResearchPlan(ctx context.Context, planID, status, summary string) error

	// CreateDecisionBrief starts a feature decision before alternatives are compared.
	CreateDecisionBrief(ctx context.Context, productID, featureID, desiredOutcome, userProblem, owner string, reviewAt *time.Time) (*DecisionBrief, error)
	// GetLatestDecisionBrief returns the newest decision brief for a feature.
	GetLatestDecisionBrief(ctx context.Context, featureID string) (*DecisionBrief, error)
	// GetDecisionBrief returns a decision brief by ID.
	GetDecisionBrief(ctx context.Context, decisionID string) (*DecisionBrief, error)
	// ListDecisionBriefs returns decision history for a feature, newest first.
	ListDecisionBriefs(ctx context.Context, featureID string) ([]DecisionBrief, error)
	// AddDecisionAlternative adds a candidate solution to a draft brief.
	AddDecisionAlternative(ctx context.Context, decisionID, name, userBenefit, strategicFit, uncertainty, effort, dependencies, maintenance string) (*DecisionAlternative, error)
	// ListDecisionAlternatives returns all candidates for a decision.
	ListDecisionAlternatives(ctx context.Context, decisionID string) ([]DecisionAlternative, error)
	// FinalizeDecision records the selected option, decision, and scope boundaries.
	FinalizeDecision(ctx context.Context, decisionID, alternativeID, status, rationale, scopeIn, scopeOut, changeCondition string) error
	// ListEvidenceLinksForTarget returns links attached to a decision or assumption.
	ListEvidenceLinksForTarget(ctx context.Context, targetType, targetID string) ([]EvidenceLink, error)

	// CreateOutcomeMeasure records the expected outcome and guardrail for a feature.
	CreateOutcomeMeasure(ctx context.Context, productID, featureID, definition, userSegment, baseline, target, observationPeriod, source, owner, guardrail string, reviewAt time.Time) (*OutcomeMeasure, error)
	// GetOutcomeMeasure returns the measure for a feature, or nil if none exists.
	GetOutcomeMeasure(ctx context.Context, featureID string) (*OutcomeMeasure, error)
	// SetOutcomeBaseline fills an initially unknown baseline without changing the target.
	SetOutcomeBaseline(ctx context.Context, measureID, baseline string) error
	// ListOutcomeObservations returns manual measurements in observation order.
	ListOutcomeObservations(ctx context.Context, measureID string) ([]OutcomeObservation, error)
	// RecordOutcomeObservation appends a dated manual measurement.
	RecordOutcomeObservation(ctx context.Context, measureID, value, guardrailValue, source string, observedAt time.Time) (*OutcomeObservation, error)
	// ReviewOutcome records the continue, change, stop, or inconclusive result.
	ReviewOutcome(ctx context.Context, measureID, status, summary string) error

	// SetNextAction saves the one consequential action for a feature.
	SetNextAction(ctx context.Context, productID, featureID, action, owner string, reviewAt time.Time, reason string) (*NextAction, error)
	// GetNextAction returns the saved action for a feature, or nil if none exists.
	GetNextAction(ctx context.Context, featureID string) (*NextAction, error)
	// ClearNextAction removes the saved action for a feature.
	ClearNextAction(ctx context.Context, featureID string) error

	// GetRoadmap returns the product strategy context, or nil if none exists.
	GetRoadmap(ctx context.Context, productID string) (*Roadmap, error)
	// SetRoadmapContext replaces the product strategy context.
	SetRoadmapContext(ctx context.Context, productID, vision, targetSegment, customerOutcomes, businessOutcomes, strategicBets, constraints, tradeoffs string) (*Roadmap, error)
	// AddRoadmapItem adds a developer-estimated initiative to the roadmap.
	AddRoadmapItem(ctx context.Context, productID, stage, initiative, outcome, rationale, uncertainty, dependencies, effort string) (*RoadmapItem, error)
	// ListRoadmapItems returns roadmap initiatives in stage/order sequence.
	ListRoadmapItems(ctx context.Context, productID string) ([]RoadmapItem, error)
	// UpdateRoadmapItemStage moves an initiative between Now, Next, and Later.
	UpdateRoadmapItemStage(ctx context.Context, productID, itemID, stage string) error
	// DeleteRoadmapItem removes an initiative from the roadmap.
	DeleteRoadmapItem(ctx context.Context, productID, itemID string) error

	// CreateLaunchReview starts a feature launch review.
	CreateLaunchReview(ctx context.Context, productID, featureID, audience, risk, benefit, discovery, onboarding string, followUpAt time.Time) (*LaunchReview, error)
	// GetLatestLaunchReview returns the current launch review for a feature.
	GetLatestLaunchReview(ctx context.Context, featureID string) (*LaunchReview, error)
	// UpdateLaunchDraft saves verified launch communication text.
	UpdateLaunchDraft(ctx context.Context, reviewID, positioning, releaseNotes, supportGuidance string) error
	// AddLaunchCheck adds a readiness item to a launch review.
	AddLaunchCheck(ctx context.Context, reviewID, category, item, owner, evidence string) (*LaunchCheck, error)
	// ListLaunchChecks returns readiness items in creation order.
	ListLaunchChecks(ctx context.Context, reviewID string) ([]LaunchCheck, error)
	// UpdateLaunchCheck updates a readiness result. A nil evidence pointer preserves existing evidence;
	// a non-nil empty pointer clears it.
	UpdateLaunchCheck(ctx context.Context, reviewID, checkID, status string, evidence *string) error
	// SetLaunchStatus records the manual launch review decision.
	SetLaunchStatus(ctx context.Context, reviewID, status, summary string) error
}
