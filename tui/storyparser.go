package tui

import (
	"strings"
)

// Story represents a parsed user story from a generated stories artifact.
type Story struct {
	Title              string
	AcceptanceCriteria string
	StoryPoints        string
	Priority           string
}

// ParseStories extracts individual stories from a Markdown stories artifact.
// Stories are separated by `---` boundaries.
func ParseStories(markdown string) []Story {
	if strings.TrimSpace(markdown) == "" {
		return nil
	}

	// Split on --- boundaries.
	sections := strings.Split(markdown, "\n---")

	var stories []Story
	for _, section := range sections {
		section = strings.TrimSpace(section)
		if section == "" {
			continue
		}

		story := parseStorySection(section)
		if story.Title != "" {
			stories = append(stories, story)
		}
	}

	return stories
}

// parseStorySection extracts a Story from a single Markdown section delimited by `---`.
// It expects a `## Story:` title line, optional `**Acceptance Criteria:**` lines, and
// optional `**Story Points:**` and `**Priority:**` fields.
func parseStorySection(section string) Story {
	var s Story
	lines := strings.Split(section, "\n")

	var acLines []string
	inAC := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		// Title: "## Story: As a ..."
		if strings.HasPrefix(trimmed, "## Story:") {
			s.Title = strings.TrimSpace(strings.TrimPrefix(trimmed, "## Story:"))
			inAC = false
			continue
		}

		// Acceptance Criteria header.
		if strings.HasPrefix(trimmed, "**Acceptance Criteria:**") {
			inAC = true
			continue
		}

		// Story Points.
		if strings.HasPrefix(trimmed, "**Story Points:**") {
			s.StoryPoints = strings.TrimSpace(strings.TrimPrefix(trimmed, "**Story Points:**"))
			inAC = false
			continue
		}

		// Priority.
		if strings.HasPrefix(trimmed, "**Priority:**") {
			s.Priority = strings.TrimSpace(strings.TrimPrefix(trimmed, "**Priority:**"))
			inAC = false
			continue
		}

		// Any other ** header ends AC collection.
		if strings.HasPrefix(trimmed, "**") && strings.Contains(trimmed, ":**") {
			inAC = false
			continue
		}

		// Collect AC lines.
		if inAC && trimmed != "" {
			acLines = append(acLines, trimmed)
		}
	}

	if len(acLines) > 0 {
		s.AcceptanceCriteria = strings.Join(acLines, "\n")
	}

	return s
}
