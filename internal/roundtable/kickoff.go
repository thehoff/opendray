package roundtable

// "Kick off project": turn a round-table discussion into a ready-to-work
// project directory. Creates (or bootstraps, via the operator-configured
// command) the folder, writes the framing documents into it, and rebinds
// the table's cwd so it becomes the project's standing council. The
// project then materialises in the Projects list automatically (that
// list is cwd-derived).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// projectNameRe keeps kickoff names shell- and path-safe: the name is
// substituted into the bootstrap command and joined into paths.
var projectNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

// bootstrapTimeout bounds the configured bootstrap command — scaffolding
// tools that push to a remote can legitimately take a while, but a hung
// command must not wedge the handler forever (see the keychain lesson).
const bootstrapTimeout = 5 * time.Minute

// BootstrapOption is one named scaffold command offered by the kickoff
// wizard. Names are shown in the UI; commands never leave the gateway.
type BootstrapOption struct {
	Name    string
	Command string
}

type kickoffRequest struct {
	ParentDir  string `json:"parent_dir"`
	Name       string `json:"name"`
	FramingDoc string `json:"framing_doc"`
	// Bootstrap selects a configured scaffold option BY NAME. Empty =
	// the built-in mkdir + git init. Unknown names are an error, not a
	// silent fallback.
	Bootstrap string `json:"bootstrap"`
}

type kickoffResponse struct {
	Cwd             string `json:"cwd"`
	BootstrapUsed   bool   `json:"bootstrap_used"`
	BootstrapOutput string `json:"bootstrap_output,omitempty"`
	KickoffDoc      string `json:"kickoff_doc"`
}

// SetBootstrapOptions wires the operator-configured scaffold options
// (config [[roundtable.bootstrap]]). Empty list = built-in only.
func (h *Handlers) SetBootstrapOptions(opts []BootstrapOption) {
	out := opts[:0]
	for _, o := range opts {
		o.Name = strings.TrimSpace(o.Name)
		o.Command = strings.TrimSpace(o.Command)
		if o.Name != "" && o.Command != "" {
			out = append(out, o)
		}
	}
	h.bootstrapOpts = out
}

// kickoffOptions lists the scaffold option names for the wizard
// dropdown. Commands are deliberately not exposed.
func (h *Handlers) kickoffOptions(w http.ResponseWriter, _ *http.Request) {
	names := make([]string, 0, len(h.bootstrapOpts))
	for _, o := range h.bootstrapOpts {
		names = append(names, o.Name)
	}
	writeJSON(w, http.StatusOK, map[string]any{"options": names})
}

func (h *Handlers) kickoff(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	id := chi.URLParam(r, "id")
	var body kickoffRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	if _, err := h.store.Get(r.Context(), id); err != nil {
		h.updateErr(w, err)
		return
	}

	name := strings.TrimSpace(body.Name)
	parent := strings.TrimSpace(body.ParentDir)
	if !projectNameRe.MatchString(name) {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "project name must match ^[a-zA-Z0-9][a-zA-Z0-9._-]*$"})
		return
	}
	if !filepath.IsAbs(parent) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "parent_dir must be absolute"})
		return
	}
	// Create the parent chain rather than rejecting it — kicking off
	// into a fresh area (~/code/newclient/…) shouldn't need a shell
	// detour first. Worst case for a typo is an empty directory.
	if err := os.MkdirAll(parent, 0o755); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": fmt.Sprintf("parent_dir: %v", err)})
		return
	}
	dir := filepath.Join(parent, name)
	if _, err := os.Stat(dir); err == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("%s already exists", dir)})
		return
	}

	resp := kickoffResponse{Cwd: dir}

	var bootstrapCmd string
	if sel := strings.TrimSpace(body.Bootstrap); sel != "" {
		for _, o := range h.bootstrapOpts {
			if o.Name == sel {
				bootstrapCmd = o.Command
				break
			}
		}
		if bootstrapCmd == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": fmt.Sprintf("unknown bootstrap option %q", sel)})
			return
		}
	}

	if bootstrapCmd != "" {
		out, err := runBootstrap(r.Context(), bootstrapCmd, name, dir, parent)
		resp.BootstrapUsed = true
		resp.BootstrapOutput = out
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{
				"error":  fmt.Sprintf("bootstrap command failed: %v", err),
				"output": tail(out, 2000),
			})
			return
		}
		// The bootstrap tool owns dir creation; verify it delivered.
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			writeJSON(w, http.StatusBadGateway, map[string]string{
				"error":  "bootstrap command succeeded but did not create the project directory",
				"output": tail(out, 2000),
			})
			return
		}
	} else {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		// Best-effort git init — a missing git binary shouldn't kill kickoff.
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		_ = exec.CommandContext(ctx, "git", "-C", dir, "init", "-b", "main").Run()
	}

	// Framing documents: the full kickoff record under docs/roundtables/,
	// plus an AGENTS.md stub so every future agent session in the folder
	// inherits the intent. AGENTS.md is appended, not overwritten — the
	// bootstrap tool may have stamped its own.
	docRel := filepath.Join("docs", "roundtables",
		fmt.Sprintf("kickoff-%s.md", time.Now().Format("2006-01-02")))
	docAbs := filepath.Join(dir, docRel)
	if err := os.MkdirAll(filepath.Dir(docAbs), 0o755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if err := os.WriteFile(docAbs, []byte(body.FramingDoc), 0o644); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	stub := fmt.Sprintf(
		"\n## Project framing (round-table kickoff %s)\n\nThis project was kicked off from a round-table discussion. The full record lives at `%s` — read it before starting work.\n",
		time.Now().Format("2006-01-02"), docRel)
	if err := appendToFileKickoff(filepath.Join(dir, "AGENTS.md"), stub); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	resp.KickoffDoc = docRel

	// Rebind: the table becomes the project's standing council.
	if err := h.store.SetCwd(r.Context(), id, dir); err != nil {
		h.updateErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// runBootstrap executes the configured command with {name}/{dir}/{parent}
// substituted (shell-quoted), cwd = parent. The command string itself is
// operator config; only the substitutions are request-derived, and name
// is already validated against projectNameRe.
func runBootstrap(ctx context.Context, cmdTmpl, name, dir, parent string) (string, error) {
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	cmdStr := strings.NewReplacer(
		"{name}", q(name),
		"{dir}", q(dir),
		"{parent}", q(parent),
	).Replace(cmdTmpl)
	cctx, cancel := context.WithTimeout(ctx, bootstrapTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "/bin/sh", "-c", cmdStr)
	cmd.Dir = parent
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func appendToFileKickoff(path, content string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(content)
	return err
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}
