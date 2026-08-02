package roundtable

import (
	"strings"
	"testing"
	"time"
)

// Golden test — pins the canonical export format. The SPA Export
// button, To-project write, kickoff prefill and Handoff write_record
// all consume this renderer; if you change the format intentionally,
// update the golden below in the same commit.
func TestRenderExport_Golden(t *testing.T) {
	now := time.Date(2026, 8, 2, 23, 45, 0, 0, time.UTC)
	rt := RoundTable{
		Topic:   "Fix the flux capacitor",
		Status:  StatusClosed,
		Cwd:     "/repo/x",
		Framing: "Council review, terse findings.",
		Seats: []Seat{
			{Provider: "claude", Persona: "drafts"},
			{Provider: "codex", Model: "gpt-5.4-codex", Persona: "reviews"},
		},
	}
	msgs := []Message{
		{Role: RoleOperator, Kind: KindMessage, Content: "Let's plan.",
			CreatedAt: time.Date(2026, 8, 2, 23, 0, 0, 0, time.UTC)},
		{Role: RoleSeat, SeatProvider: "codex", Kind: KindSummary, Content: "**Plan**: do X.",
			CreatedAt: time.Date(2026, 8, 2, 23, 30, 0, 0, time.UTC)},
	}
	filename, content := RenderExport(rt, msgs, now)

	if filename != "fix-the-flux-capacitor-2026-08-02.md" {
		t.Fatalf("filename = %q", filename)
	}
	golden := strings.Join([]string{
		"# Round Table: Fix the flux capacitor",
		"",
		"- **Status:** closed",
		"- **Project:** `/repo/x`",
		"- **Members:** claude — drafts; codex (gpt-5.4-codex) — reviews",
		"- **Exported:** 2026-08-02 23:45 UTC",
		"",
		"## Framing",
		"",
		"Council review, terse findings.",
		"",
		"---",
		"",
		"### Operator · 2026-08-02 23:00",
		"",
		"Let's plan.",
		"",
		"### codex — Summary · 2026-08-02 23:30",
		"",
		"**Plan**: do X.",
		"",
		"",
	}, "\n")
	if content != golden {
		t.Fatalf("export drifted from golden:\n--- got ---\n%s\n--- want ---\n%s", content, golden)
	}
}

func TestExportSlug(t *testing.T) {
	cases := map[string]string{
		"":            "round-table",
		"Hello World": "hello-world",
		"a!!b":        "a-b",
		strings.Repeat("x", 80): strings.Repeat("x", 60),
	}
	for in, want := range cases {
		if got := ExportSlug(in); got != want {
			t.Errorf("ExportSlug(%q) = %q, want %q", in, got, want)
		}
	}
}
