package ai

import (
	"strings"
	"testing"
)

func TestBuildEvidenceExtractionRequestUsesSelectedSource(t *testing.T) {
	req := BuildEvidenceExtractionRequest(nil, nil, "interview.md", "Users export CSV weekly.")
	if !strings.Contains(req.System, "interview.md") || !strings.Contains(req.System, "Users export CSV weekly.") {
		t.Fatalf("request omitted selected source: %q", req.System)
	}
	if !strings.Contains(req.System, "Return JSON only") {
		t.Error("request should require machine-readable findings")
	}
}

func TestParseEvidenceFindings(t *testing.T) {
	findings, err := ParseEvidenceFindings("```json\n{\"findings\":[{\"kind\":\"quotation\",\"text\":\"We export weekly.\"},{\"kind\":\"inference\",\"text\":\"Export is recurring work.\"}]}\n```")
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 2 || findings[1].Kind != "inference" {
		t.Fatalf("findings = %+v, want quotation and inference", findings)
	}
}

func TestParseEvidenceFindingsRejectsUnsupportedClaim(t *testing.T) {
	_, err := ParseEvidenceFindings(`{"findings":[{"kind":"demand","text":"Users want it"}]}`)
	if err == nil {
		t.Fatal("expected invalid finding kind error")
	}
}
