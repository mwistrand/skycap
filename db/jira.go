package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// RecordJiraIssue records a pushed Jira issue for a story in an artifact.
func (s *SQLiteStore) RecordJiraIssue(ctx context.Context, artifactID string, storyIndex int, issueKey, issueID string) error {
	id := uuid.New().String()
	now := time.Now().UTC()

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO jira_issues (id, artifact_id, story_index, jira_issue_key, jira_issue_id, pushed_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		id, artifactID, storyIndex, issueKey, issueID, now,
	)
	if err != nil {
		return fmt.Errorf("record jira issue: %w", err)
	}
	return nil
}

// GetJiraIssues returns all tracked Jira issues for an artifact.
func (s *SQLiteStore) GetJiraIssues(ctx context.Context, artifactID string) ([]JiraIssue, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, artifact_id, story_index, jira_issue_key, jira_issue_id, pushed_at, last_synced
		 FROM jira_issues WHERE artifact_id = ? ORDER BY story_index`, artifactID,
	)
	if err != nil {
		return nil, fmt.Errorf("get jira issues: %w", err)
	}
	defer rows.Close()

	var issues []JiraIssue
	for rows.Next() {
		var ji JiraIssue
		if err := rows.Scan(&ji.ID, &ji.ArtifactID, &ji.StoryIndex, &ji.JiraIssueKey, &ji.JiraIssueID, &ji.PushedAt, &ji.LastSynced); err != nil {
			return nil, fmt.Errorf("scan jira issue: %w", err)
		}
		issues = append(issues, ji)
	}
	return issues, rows.Err()
}

// UpdateJiraSync updates the last_synced timestamp for a Jira issue.
func (s *SQLiteStore) UpdateJiraSync(ctx context.Context, issueID string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE jira_issues SET last_synced = ? WHERE jira_issue_id = ?`,
		time.Now().UTC(), issueID,
	)
	if err != nil {
		return fmt.Errorf("update jira sync: %w", err)
	}
	return nil
}

// GetArtifactByType returns the newest finalized artifact by product, feature, and type.
func (s *SQLiteStore) GetArtifactByType(ctx context.Context, productID string, featureID *string, artifactType string) (*Artifact, error) {
	return s.getArtifactByType(ctx, productID, featureID, artifactType, nil)
}

// GetCheckoutStories finds the newest finalized stories generated in the checkout supplying the Jira project key.
func (s *SQLiteStore) GetCheckoutStories(ctx context.Context, productID, featureID, projectDir string) (*Artifact, error) {
	if projectDir == "" {
		return nil, nil
	}
	return s.getArtifactByType(ctx, productID, &featureID, "stories", &projectDir)
}

func (s *SQLiteStore) getArtifactByType(ctx context.Context, productID string, featureID *string, artifactType string, projectDir *string) (*Artifact, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, product_id, feature_id, type, title, file_path, file_identity, draft, file_owned, project_dir, docs_dir, source_of_truth, review_status, review_reason, proposed_revision, stakeholder_update, generated_at, updated_at
		 FROM artifacts WHERE product_id = ? AND feature_id IS ? AND type = ? AND draft = 0 AND file_owned = 1
		 AND (? IS NULL OR project_dir = ?) ORDER BY generated_at DESC, rowid DESC LIMIT 1`,
		productID, featureID, artifactType, projectDir, projectDir)

	var a Artifact
	err := row.Scan(&a.ID, &a.ProductID, &a.FeatureID, &a.Type, &a.Title, &a.FilePath, &a.FileIdentity, &a.Draft, &a.FileOwned, &a.Directory.Project, &a.Directory.Docs, &a.SourceOfTruth, &a.ReviewStatus, &a.ReviewReason, &a.ProposedRevision, &a.StakeholderUpdate, &a.GeneratedAt, &a.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get artifact by type: %w", err)
	}
	return &a, nil
}
