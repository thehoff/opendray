package roundtable

// Round-table profiles: named, reusable table configurations (seat
// roster incl. per-seat model / persona, plus framing) so the operator
// picks a panel instead of rebuilding it per discussion. Additive
// feature over 0082_round_table_profiles; CRUD only — applying a
// profile happens client-side in the create dialog.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// Profile is one saved configuration.
type Profile struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Seats     []Seat    `json:"seats"`
	Framing   string    `json:"framing,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

var ErrDuplicateProfileName = errors.New("roundtable: profile name already in use")

// ListProfiles returns every profile, newest first.
func (st *Store) ListProfiles(ctx context.Context) ([]Profile, error) {
	rows, err := st.pool.Query(ctx, `
		SELECT id, name, seats, framing, created_at, updated_at
		  FROM round_table_profiles
		 ORDER BY updated_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("roundtable: list profiles: %w", err)
	}
	defer rows.Close()
	out := []Profile{}
	for rows.Next() {
		var p Profile
		var seatsJSON []byte
		if err := rows.Scan(&p.ID, &p.Name, &seatsJSON, &p.Framing, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, fmt.Errorf("roundtable: scan profile: %w", err)
		}
		if err := json.Unmarshal(seatsJSON, &p.Seats); err != nil {
			return nil, fmt.Errorf("roundtable: profile %s seats: %w", p.ID, err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CreateProfile validates the seat list with the same rules as a live
// table (normalizeSeats) and inserts.
func (st *Store) CreateProfile(ctx context.Context, name string, seats []Seat, framing string) (Profile, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Profile{}, errors.New("roundtable: profile name required")
	}
	norm, err := normalizeSeats(seats)
	if err != nil {
		return Profile{}, err
	}
	seatsJSON, err := json.Marshal(norm)
	if err != nil {
		return Profile{}, err
	}
	p := Profile{ID: newID("rtp_"), Name: name, Seats: norm, Framing: strings.TrimSpace(framing)}
	err = st.pool.QueryRow(ctx, `
		INSERT INTO round_table_profiles (id, name, seats, framing)
		VALUES ($1, $2, $3, $4)
		RETURNING created_at, updated_at`,
		p.ID, p.Name, seatsJSON, p.Framing).Scan(&p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return Profile{}, ErrDuplicateProfileName
		}
		return Profile{}, fmt.Errorf("roundtable: create profile: %w", err)
	}
	return p, nil
}

// DeleteProfile removes one profile by id.
func (st *Store) DeleteProfile(ctx context.Context, id string) error {
	tag, err := st.pool.Exec(ctx,
		`DELETE FROM round_table_profiles WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("roundtable: delete profile: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// MountProfiles registers the profile CRUD routes. Kept separate from
// Mount so the wiring block in app.go stays a one-liner per surface.
func (h *Handlers) MountProfiles(r chi.Router) {
	r.Route("/round-table-profiles", func(r chi.Router) {
		r.Get("/", h.listProfiles)
		r.Post("/", h.createProfile)
		r.Delete("/{id}", h.deleteProfile)
	})
}

func (h *Handlers) listProfiles(w http.ResponseWriter, r *http.Request) {
	out, err := h.store.ListProfiles(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": out})
}

func (h *Handlers) createProfile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name    string `json:"name"`
		Seats   []Seat `json:"seats"`
		Framing string `json:"framing"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	p, err := h.store.CreateProfile(r.Context(), body.Name, body.Seats, body.Framing)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, ErrDuplicateProfileName) {
			status = http.StatusConflict
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (h *Handlers) deleteProfile(w http.ResponseWriter, r *http.Request) {
	if err := h.store.DeleteProfile(r.Context(), chi.URLParam(r, "id")); err != nil {
		if errors.Is(err, ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
