package handlers

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/google/uuid"
	"github.com/tyler-rafferty2/GuessWho/internal/middleware"
	"github.com/tyler-rafferty2/GuessWho/internal/services"
)

type DailyHandler struct {
	Service *services.DailyGameService
}

func writeDailyJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeDailyError(w http.ResponseWriter, status int, msg string) {
	writeDailyJSON(w, status, map[string]string{"error": msg})
}

func (h *DailyHandler) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, services.ErrQuestionLength), errors.Is(err, services.ErrNotOnBoard):
		writeDailyError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, services.ErrPuzzleChanged):
		writeDailyError(w, http.StatusConflict, "Today's puzzle changed — reloading.")
	case errors.Is(err, services.ErrAttemptFinished),
		errors.Is(err, services.ErrMustGuess),
		errors.Is(err, services.ErrTooManyInvalid):
		writeDailyError(w, http.StatusConflict, err.Error())
	case errors.Is(err, services.ErrAIUnavailable):
		log.Printf("daily: AI unavailable: %v", err)
		writeDailyError(w, http.StatusServiceUnavailable, "The answer machine is resting — try again in a bit.")
	case errors.Is(err, services.ErrNoEligibleSet), errors.Is(err, services.ErrBeforeLaunch):
		writeDailyError(w, http.StatusServiceUnavailable, "Today's puzzle isn't ready yet.")
	default:
		log.Printf("daily: unexpected error: %v", err)
		writeDailyError(w, http.StatusInternalServerError, "something went wrong")
	}
}

// parseClientPuzzleID parses the optional puzzleId from an ask/guess body.
// Missing or malformed ids return uuid.Nil, which skips the stale-page check.
func parseClientPuzzleID(raw string) uuid.UUID {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil
	}
	return id
}

func decodeDailyBody(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeDailyError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

// GET /daily
func (h *DailyHandler) StateHandler(w http.ResponseWriter, r *http.Request) {
	user := middleware.GetUserFromContext(r)
	view, err := h.Service.State(user.ID)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeDailyJSON(w, http.StatusOK, view)
}

// POST /daily/question
func (h *DailyHandler) AskHandler(w http.ResponseWriter, r *http.Request) {
	user := middleware.GetUserFromContext(r)
	var req struct {
		Question string `json:"question"`
		PuzzleID string `json:"puzzleId"`
	}
	if !decodeDailyBody(w, r, &req) {
		return
	}
	res, err := h.Service.AskPuzzle(r.Context(), user.ID, middleware.ClientIP(r), req.Question, parseClientPuzzleID(req.PuzzleID))
	if err != nil {
		h.fail(w, err)
		return
	}
	writeDailyJSON(w, http.StatusOK, res)
}

// POST /daily/guess
func (h *DailyHandler) GuessHandler(w http.ResponseWriter, r *http.Request) {
	user := middleware.GetUserFromContext(r)
	var req struct {
		CharacterID string `json:"characterId"`
		PuzzleID    string `json:"puzzleId"`
	}
	if !decodeDailyBody(w, r, &req) {
		return
	}
	charID, err := uuid.Parse(req.CharacterID)
	if err != nil {
		writeDailyError(w, http.StatusBadRequest, "invalid characterId")
		return
	}
	view, err := h.Service.GuessPuzzle(user.ID, charID, parseClientPuzzleID(req.PuzzleID))
	if err != nil {
		h.fail(w, err)
		return
	}
	writeDailyJSON(w, http.StatusOK, view)
}

// GET /daily/stats
func (h *DailyHandler) StatsHandler(w http.ResponseWriter, r *http.Request) {
	user := middleware.GetUserFromContext(r)
	if user.IsGuest {
		writeDailyError(w, http.StatusForbidden, "stats are only stored for signed-in accounts")
		return
	}
	stats, err := h.Service.Stats(user.ID)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeDailyJSON(w, http.StatusOK, stats)
}
