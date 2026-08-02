package roundtable

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ConcludeOpts extends Handoff with the "conclude" behaviour: write the
// full thread export into the project as a durable record and point the
// spawned session at that FILE instead of pasting a condensed seed. The
// record survives context compaction, is grep-able mid-task, reviewable
// in git, and readable by any future session.
type ConcludeOpts struct {
	// WriteRecord turns conclude mode on.
	WriteRecord bool
	// Objective is the operator's one-line definition of done. Required
	// in conclude mode — a discussion record holds three ideas and one
	// decision; this line disambiguates which to act on.
	Objective string
}

// LaunchSpec describes the real agent session to spawn when handing a
// discussion off for execution. The executor runs with FULL tool access
// (unlike the read-only headless chat members), so it can actually read,
// edit, and add files.
type LaunchSpec struct {
	Cwd        string
	Name       string
	SeedPrompt string
	ProviderID string
	Model      string
	AccountID  string
	// Args are extra CLI flags for the spawned session — e.g. the
	// provider's bypass/autonomy flag (--dangerously-skip-permissions,
	// --dangerously-bypass-approvals-and-sandbox) when the operator opts
	// into skip-permissions / YOLO mode, mirroring normal session creation.
	Args []string
}

// SessionLauncher spawns / drives full agent sessions. Implemented in the app
// over session.Manager — roundtable never imports internal/session.
type SessionLauncher interface {
	// Launch spawns a NEW session and seeds it with the prompt.
	Launch(ctx context.Context, spec LaunchSpec) (sessionID string, err error)
	// Alive reports whether a previously-spawned session still exists and is
	// not in a terminal state.
	Alive(ctx context.Context, sessionID string) bool
	// Deliver types a prompt into an existing (alive) session as a follow-up.
	Deliver(ctx context.Context, sessionID, prompt string) error
}

// WithSessionLauncher enables the execution handoff. Nil → Handoff 503s.
func (s *Service) WithSessionLauncher(l SessionLauncher) *Service {
	s.sessions = l
	return s
}

// ErrHandoffUnavailable is returned when no session launcher is wired.
var ErrHandoffUnavailable = errors.New("roundtable: handoff not configured")

// Handoff spawns a real agent session in cwd, seeded with the discussion, to
// actually implement the changes the group agreed on. The round table
// members only ever chat (read-only, headless); this is the bridge from
// "议" to "做". Returns the new session id (link to it in the sessions view).
//
// The seed is the latest summary if one exists, else the whole transcript.
//
// If the table already handed off to a session that is STILL ALIVE and the
// caller didn't force a new one, the new plan is delivered into that same
// session as a follow-up (it already has the context + working tree + cwd) —
// rather than spawning a second session. Otherwise a NEW session is spawned
// with the operator-chosen executor (any available provider — it need not be
// a discussion member; when it does match a seat its model/account are
// inherited unless overridden).
func (s *Service) Handoff(ctx context.Context, id, cwd, provider, model, accountID string, forceNew bool, args []string, opts ConcludeOpts) (sessionID, record string, err error) {
	if s.sessions == nil {
		return "", "", ErrHandoffUnavailable
	}
	rt, err := s.store.Get(ctx, id)
	if err != nil {
		return "", "", err
	}

	// Conclude mode: the record is a snapshot, so the discussion must be
	// closed first (no reply goroutines still appending), and the
	// operator must say what "done" means.
	if opts.WriteRecord {
		if rt.Status != StatusClosed {
			return "", "", errors.New("roundtable: close the discussion before concluding — the record is a snapshot of a finished conversation")
		}
		if strings.TrimSpace(opts.Objective) == "" {
			return "", "", errors.New("roundtable: conclude needs an objective (one line: what does done mean?)")
		}
		if strings.TrimSpace(rt.Cwd) == "" && strings.TrimSpace(cwd) == "" {
			return "", "", errors.New("roundtable: conclude needs a bound project (cwd)")
		}
	}

	// In conclude mode the durable record is written BEFORE any session
	// work — if everything after fails, the operator still has the file.
	recordCwd := strings.TrimSpace(cwd)
	if recordCwd == "" {
		recordCwd = strings.TrimSpace(rt.Cwd)
	}
	if opts.WriteRecord {
		record, err = s.writeRecord(ctx, rt, recordCwd)
		if err != nil {
			return "", "", err
		}
	}

	// Continue in the prior execution session when it's still alive.
	if !forceNew && strings.TrimSpace(rt.ResultingSessionID) != "" &&
		s.sessions.Alive(ctx, rt.ResultingSessionID) {
		var seed string
		if opts.WriteRecord {
			seed = concludeSeed(record, opts.Objective)
		} else {
			seed, err = s.buildHandoffSeed(ctx, rt, true)
			if err != nil {
				return "", "", err
			}
		}
		if err := s.sessions.Deliver(ctx, rt.ResultingSessionID, seed); err != nil {
			return "", "", fmt.Errorf("roundtable: deliver to session: %w", err)
		}
		_, _ = s.store.AppendMessage(ctx, Message{
			RoundTableID: id, Role: RoleSystem,
			Content: continueMessage(rt.ResultingSessionID, record, opts.Objective),
		})
		s.announce(id)
		return rt.ResultingSessionID, record, nil
	}

	// New session — needs a project path and an executor.
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		cwd = strings.TrimSpace(rt.Cwd)
	}
	if cwd == "" {
		return "", "", errors.New("roundtable: a project path is required to execute")
	}
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return "", "", errors.New("roundtable: pick an executor")
	}
	// Inherit the seat's model/account when the executor is one of the
	// discussion's members and the caller didn't override them.
	for _, seat := range rt.Seats {
		if seat.Provider == provider {
			if model == "" {
				model = seat.Model
			}
			if accountID == "" {
				accountID = seat.AccountID
			}
			break
		}
	}

	var seed string
	if opts.WriteRecord {
		seed = concludeSeed(record, opts.Objective)
	} else {
		seed, err = s.buildHandoffSeed(ctx, rt, false)
		if err != nil {
			return "", "", err
		}
	}
	name := "round table: " + firstNonEmpty(rt.Topic, "chat")
	sid, err := s.sessions.Launch(ctx, LaunchSpec{
		Cwd: cwd, Name: name, SeedPrompt: seed,
		ProviderID: provider, Model: model, AccountID: accountID,
		Args: args,
	})
	if err != nil {
		return "", record, fmt.Errorf("roundtable: launch session: %w", err)
	}
	_ = s.store.SetResultingSession(ctx, id, sid)
	sysMsg := fmt.Sprintf("Handed off to session %s in %s to implement the plan.", sid, cwd)
	if opts.WriteRecord {
		sysMsg = fmt.Sprintf("Concluded: full record at `%s`, working session %s spawned in %s. Objective: %s",
			record, sid, cwd, opts.Objective)
	}
	_, _ = s.store.AppendMessage(ctx, Message{
		RoundTableID: id, Role: RoleSystem,
		Content: sysMsg,
	})
	s.announce(id)
	return sid, record, nil
}

// concludeSeed is the pointer prompt: the durable file is the payload.
func concludeSeed(record, objective string) string {
	return fmt.Sprintf(
		"Read %s — the full round-table record for this task.\n\nObjective: %s\n\nWork in this repository; follow the record's conclusions unless the code contradicts them. Re-read the record if you lose context.",
		record, objective)
}

func continueMessage(sid, record, objective string) string {
	if record == "" {
		return fmt.Sprintf("Continued in the existing session %s.", sid)
	}
	return fmt.Sprintf("Concluded: full record at `%s`, delivered to the existing session %s. Objective: %s", record, sid, objective)
}

// writeRecord renders the full thread and writes it atomically under
// <cwd>/docs/roundtables/. Returns the cwd-relative path. The cwd is
// symlink-resolved before joining so a hostile link inside the repo
// can't redirect the write; O_EXCL makes collision handling atomic.
func (s *Service) writeRecord(ctx context.Context, rt RoundTable, cwd string) (string, error) {
	resolved, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return "", fmt.Errorf("roundtable: resolve project path: %w", err)
	}
	msgs, err := s.store.MessagesAll(ctx, rt.ID)
	if err != nil {
		return "", err
	}
	if len(msgs) == 0 {
		return "", errors.New("roundtable: nothing to record — the discussion is empty")
	}
	filename, content := RenderExport(rt, msgs, time.Now())
	dir := filepath.Join(resolved, "docs", "roundtables")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("roundtable: cannot create %s: %w", dir, err)
	}
	base := strings.TrimSuffix(filename, ".md")
	for i := 0; ; i++ {
		name := filename
		switch {
		case i > 0 && i < 10:
			name = fmt.Sprintf("%s-%d.md", base, i+1)
		case i >= 10:
			name = fmt.Sprintf("%s-%d.md", base, time.Now().Unix())
		}
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) && i < 11 {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("roundtable: write record: %w", err)
		}
		_, werr := f.WriteString(content)
		cerr := f.Close()
		if werr != nil || cerr != nil {
			return "", fmt.Errorf("roundtable: write record: %v %v", werr, cerr)
		}
		return filepath.Join("docs", "roundtables", name), nil
	}
}

// buildHandoffSeed prefers the most recent summary (concise, decisive);
// falls back to the full transcript when the operator never summarized.
// continuing=true frames it as a follow-up for a session already working on
// this table (it has the earlier context), rather than a fresh takeover.
func (s *Service) buildHandoffSeed(ctx context.Context, rt RoundTable, continuing bool) (string, error) {
	msgs, err := s.store.Messages(ctx, rt.ID, 500)
	if err != nil {
		return "", fmt.Errorf("load messages: %w", err)
	}

	var summary string
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Kind == KindSummary {
			summary = strings.TrimSpace(msgs[i].Content)
			break
		}
	}

	var b strings.Builder
	if continuing {
		fmt.Fprintf(&b, "The group chat about %q continued. Here is the latest agreed plan — pick up from your current work and apply it.\n\n",
			firstNonEmpty(rt.Topic, "the discussion"))
	} else {
		fmt.Fprintf(&b, "You are taking over from a multi-model group chat about %q to IMPLEMENT what was agreed.\n\n",
			firstNonEmpty(rt.Topic, "the discussion"))
	}
	if summary != "" {
		b.WriteString("Here is the agreed plan (a summary of the discussion):\n\n")
		b.WriteString(summary)
		b.WriteString("\n\n")
	} else {
		b.WriteString("Here is the full discussion:\n\n")
		for _, m := range msgs {
			b.WriteString(speakerLabel(m, ""))
			b.WriteString(": ")
			b.WriteString(strings.TrimSpace(m.Content))
			b.WriteString("\n\n")
		}
	}
	b.WriteString("Now do the work in THIS project: read the relevant files first, then make the edits / add the files the plan calls for, and explain what you changed. ")
	b.WriteString("If the plan is ambiguous or a change is large/destructive, ask before proceeding.")
	return b.String(), nil
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
