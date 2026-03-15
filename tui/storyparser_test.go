package tui

import (
	"testing"
)

const singleStory = `## Story: As a developer, I want to push stories to Jira so that I can track progress

**Acceptance Criteria:**
- Given a stories artifact exists, when I run /export jira, then stories are created in Jira
- Given a story was already pushed, when content changes, then the Jira issue is updated

**Story Points:** 3
**Priority:** High
---`

const multipleStories = `## Story: As a developer, I want to create a product so that I can start PM work

**Acceptance Criteria:**
- Given I run /product new, when I provide a name, then a product record is created

**Story Points:** 2
**Priority:** High
---

## Story: As a developer, I want to generate a PRD so that I have a clear spec

**Acceptance Criteria:**
- Given intake is complete, when I run /generate prd, then a PRD file is created

**Story Points:** 5
**Priority:** Medium
---

## Story: As a developer, I want to view status so that I know what's done

**Acceptance Criteria:**
- Given I have a product, when I run /status, then I see session and artifact info

**Story Points:** 1
**Priority:** Low
---`

func TestParseSingleStory(t *testing.T) {
	stories := ParseStories(singleStory)
	if len(stories) != 1 {
		t.Fatalf("len = %d, want 1", len(stories))
	}

	s := stories[0]
	if s.Title == "" {
		t.Error("expected non-empty title")
	}
	if s.StoryPoints != "3" {
		t.Errorf("StoryPoints = %q, want %q", s.StoryPoints, "3")
	}
	if s.Priority != "High" {
		t.Errorf("Priority = %q, want %q", s.Priority, "High")
	}
	if s.AcceptanceCriteria == "" {
		t.Error("expected non-empty acceptance criteria")
	}
}

func TestParseMultipleStories(t *testing.T) {
	stories := ParseStories(multipleStories)
	if len(stories) != 3 {
		t.Fatalf("len = %d, want 3", len(stories))
	}

	if stories[0].StoryPoints != "2" {
		t.Errorf("story 0 points = %q, want %q", stories[0].StoryPoints, "2")
	}
	if stories[1].Priority != "Medium" {
		t.Errorf("story 1 priority = %q, want %q", stories[1].Priority, "Medium")
	}
	if stories[2].StoryPoints != "1" {
		t.Errorf("story 2 points = %q, want %q", stories[2].StoryPoints, "1")
	}
}

func TestParseEmptyInput(t *testing.T) {
	stories := ParseStories("")
	if len(stories) != 0 {
		t.Errorf("len = %d, want 0", len(stories))
	}

	stories = ParseStories("   \n  \n  ")
	if len(stories) != 0 {
		t.Errorf("whitespace: len = %d, want 0", len(stories))
	}
}

func TestParseMissingFields(t *testing.T) {
	md := `## Story: As a user, I want something

---`
	stories := ParseStories(md)
	if len(stories) != 1 {
		t.Fatalf("len = %d, want 1", len(stories))
	}
	if stories[0].StoryPoints != "" {
		t.Errorf("StoryPoints = %q, want empty", stories[0].StoryPoints)
	}
	if stories[0].Priority != "" {
		t.Errorf("Priority = %q, want empty", stories[0].Priority)
	}
}

func TestParseNoStoryHeader(t *testing.T) {
	md := `Just some random text without a story header.
---`
	stories := ParseStories(md)
	if len(stories) != 0 {
		t.Errorf("len = %d, want 0 (no ## Story: header)", len(stories))
	}
}
