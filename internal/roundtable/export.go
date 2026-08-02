package roundtable

// Canonical markdown export of a round-table thread. This is THE
// renderer: the SPA's Export button, the "To project" write, the
// kickoff framing prefill and Handoff's write_record all consume it
// (GET /round-tables/{id}/export.md or server-side), so the format
// cannot drift between client and server. Change it here, fix the
// golden test, done.

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// ExportSlug turns a topic into a filesystem-safe slug (max 60 chars,
// "round-table" fallback) — mirror of the retired SPA helper.
func ExportSlug(topic string) string {
	s := slugRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(topic)), "-")
	s = strings.Trim(s, "-")
	if len(s) > 60 {
		s = s[:60]
		s = strings.Trim(s, "-")
	}
	if s == "" {
		return "round-table"
	}
	return s
}

// RenderExport renders the full thread. Filename carries the date so
// repeated exports of a living discussion sort chronologically.
func RenderExport(rt RoundTable, msgs []Message, now time.Time) (filename, content string) {
	var b strings.Builder
	fmt.Fprintf(&b, "# Round Table: %s\n\n", firstNonEmpty(rt.Topic, "Untitled"))
	fmt.Fprintf(&b, "- **Status:** %s\n", rt.Status)
	if rt.Cwd != "" {
		fmt.Fprintf(&b, "- **Project:** `%s`\n", rt.Cwd)
	}
	seats := make([]string, 0, len(rt.Seats))
	for _, s := range rt.Seats {
		part := s.Provider
		if s.Name != "" {
			part = s.Name + " [" + s.Provider + "]"
		}
		if s.Model != "" {
			part += " (" + s.Model + ")"
		}
		if s.Persona != "" {
			part += " — " + s.Persona
		}
		seats = append(seats, part)
	}
	fmt.Fprintf(&b, "- **Members:** %s\n", strings.Join(seats, "; "))
	fmt.Fprintf(&b, "- **Exported:** %s\n", now.Format("2006-01-02 15:04 MST"))
	if f := strings.TrimSpace(rt.Framing); f != "" {
		b.WriteString("\n## Framing\n\n")
		b.WriteString(f)
		b.WriteString("\n")
	}
	b.WriteString("\n---\n\n")
	for _, m := range msgs {
		who := m.SeatName
		if who == "" {
			who = m.SeatProvider
		}
		switch m.Role {
		case RoleOperator:
			who = "Operator"
		case RoleSystem:
			who = "System"
		default:
			if who == "" {
				who = "member"
			}
		}
		tag := ""
		if m.Kind == KindSummary {
			tag = " — Summary"
		}
		fmt.Fprintf(&b, "### %s%s · %s\n\n", who, tag, m.CreatedAt.Format("2006-01-02 15:04"))
		b.WriteString(strings.TrimSpace(m.Content))
		b.WriteString("\n\n")
	}
	return fmt.Sprintf("%s-%s.md", ExportSlug(rt.Topic), now.Format("2006-01-02")),
		b.String()
}
