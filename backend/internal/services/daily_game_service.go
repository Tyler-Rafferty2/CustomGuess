package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/tyler-rafferty2/GuessWho/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	DailyMaxQuestions     = 6
	DailyMaxInvalid       = 15
	DailyInvalidMessage   = "Ask a yes/no question about how they look."
	dailyStatusNotStarted = "not_started"
	dailyStatusInProgress = "in_progress"
	dailyStatusWon        = "won"
	dailyStatusLost       = "lost"
)

var (
	ErrAttemptFinished = errors.New("today's puzzle is already finished")
	ErrMustGuess       = errors.New("all questions used, make your guess")
	ErrTooManyInvalid  = errors.New("too many invalid questions")
	ErrNotOnBoard      = errors.New("character is not on today's board")
	ErrAIUnavailable   = errors.New("the answer machine is resting, try again later")
	// ErrPuzzleChanged: the client's puzzleId is no longer today's puzzle
	// (midnight rollover, or the admin replaced today's puzzle).
	ErrPuzzleChanged = errors.New("today's puzzle changed")
)

// DailyGameService runs a player's daily attempt: state, questions, guess, stats.
type DailyGameService struct {
	DB      *gorm.DB
	Puzzles *DailyPuzzleService
	AI      Answerer
	Budget  *DailyBudget
	Now     func() time.Time
}

type DailyCharacterView struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Image string    `json:"image"`
}

type DailyStateView struct {
	PuzzleID         uuid.UUID              `json:"puzzleId"`
	Number           int                    `json:"number"`
	Date             string                 `json:"date"`
	SetName          string                 `json:"setName"`
	CreatorUserID    *uuid.UUID             `json:"creatorUserId"`
	CreatorName      string                 `json:"creatorName"`
	Board            []DailyCharacterView   `json:"board"`
	Questions        []models.DailyQuestion `json:"questions"`
	Used             int                    `json:"used"`
	Max              int                    `json:"max"`
	Status           string                 `json:"status"`
	GuessCharacterID *uuid.UUID             `json:"guessCharacterId"`
	Score            *int                   `json:"score"`
	Hidden           *DailyCharacterView    `json:"hidden,omitempty"`
	NextRollover     time.Time              `json:"nextRollover"`
}

type DailyAskResult struct {
	Verdict string         `json:"verdict"`
	Counted bool           `json:"counted"`
	Message string         `json:"message,omitempty"`
	State   DailyStateView `json:"state"`
}

type DailyStatsView struct {
	Played        int            `json:"played"`
	Wins          int            `json:"wins"`
	CurrentStreak int            `json:"currentStreak"`
	MaxStreak     int            `json:"maxStreak"`
	Distribution  map[string]int `json:"distribution"` // "1".."DailyMaxQuestions", "X"
}

func (s *DailyGameService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func decodeQuestions(a *models.DailyAttempt) ([]models.DailyQuestion, error) {
	qs := []models.DailyQuestion{}
	if a == nil || len(a.Questions) == 0 {
		return qs, nil
	}
	if err := json.Unmarshal(a.Questions, &qs); err != nil {
		return nil, fmt.Errorf("decode attempt questions: %w", err)
	}
	if qs == nil {
		qs = []models.DailyQuestion{}
	}
	return qs, nil
}

func countUsage(qs []models.DailyQuestion) (counted, invalid int) {
	for _, q := range qs {
		if q.Counted {
			counted++
		} else {
			invalid++
		}
	}
	return
}

func isVerdict(v string) bool {
	switch v {
	case models.VerdictYes, models.VerdictNo, models.VerdictUnclear, models.VerdictInvalid:
		return true
	}
	return false
}

func findCharacter(p *models.DailyPuzzle, id uuid.UUID) *models.DailyPuzzleCharacter {
	for i := range p.Characters {
		if p.Characters[i].ID == id {
			return &p.Characters[i]
		}
	}
	return nil
}

// lockAttempt creates the attempt if missing, then loads it FOR UPDATE.
// Must be called inside a transaction.
func (s *DailyGameService) lockAttempt(tx *gorm.DB, puzzleID, userID uuid.UUID) (*models.DailyAttempt, error) {
	err := tx.Exec(`INSERT INTO daily_attempts (id, puzzle_id, user_id, questions, status, started_at)
		VALUES (?, ?, ?, '[]'::jsonb, ?, ?)
		ON CONFLICT (puzzle_id, user_id) DO NOTHING`,
		uuid.New(), puzzleID, userID, dailyStatusInProgress, s.now()).Error
	if err != nil {
		return nil, err
	}
	var a models.DailyAttempt
	err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("puzzle_id = ? AND user_id = ?", puzzleID, userID).
		First(&a).Error
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// findAttempt loads the attempt without creating it (nil if none).
func (s *DailyGameService) findAttempt(puzzleID, userID uuid.UUID) (*models.DailyAttempt, error) {
	var rows []models.DailyAttempt
	err := s.DB.Where("puzzle_id = ? AND user_id = ?", puzzleID, userID).Limit(1).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// checkOpen enforces the pre-question limits on a locked attempt.
func checkOpen(a *models.DailyAttempt, qs []models.DailyQuestion) error {
	if a.Status != dailyStatusInProgress {
		return ErrAttemptFinished
	}
	if counted, _ := countUsage(qs); counted >= DailyMaxQuestions {
		return ErrMustGuess
	}
	return nil
}

// appendLocked re-checks every limit on a locked attempt and appends the
// question, updating a.Questions in place.
func appendLocked(tx *gorm.DB, a *models.DailyAttempt, question, verdict string) error {
	qs, err := decodeQuestions(a)
	if err != nil {
		return err
	}
	if err := checkOpen(a, qs); err != nil {
		return err
	}
	if verdict == models.VerdictInvalid {
		if _, invalid := countUsage(qs); invalid >= DailyMaxInvalid {
			return ErrTooManyInvalid
		}
	}
	qs = append(qs, models.DailyQuestion{
		Question: question,
		Verdict:  verdict,
		Counted:  verdict != models.VerdictInvalid,
	})
	b, err := json.Marshal(qs)
	if err != nil {
		return err
	}
	if err := tx.Exec(`UPDATE daily_attempts SET questions = ?::jsonb WHERE id = ?`, string(b), a.ID).Error; err != nil {
		return err
	}
	a.Questions = b
	return nil
}

func (s *DailyGameService) creatorName(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	var names []string
	if err := s.DB.Model(&models.User{}).Where("id = ?", *id).Limit(1).Pluck("username", &names).Error; err != nil {
		log.Printf("daily: creator lookup: %v", err)
		return ""
	}
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

func (s *DailyGameService) buildState(p *models.DailyPuzzle, a *models.DailyAttempt) (DailyStateView, error) {
	board := make([]DailyCharacterView, 0, len(p.Characters))
	for _, c := range p.Characters {
		board = append(board, DailyCharacterView{ID: c.ID, Name: c.Name, Image: c.Image})
	}
	sort.Slice(board, func(i, j int) bool { return board[i].ID.String() < board[j].ID.String() })

	v := DailyStateView{
		PuzzleID:      p.ID,
		Number:        p.Number,
		Date:          normalizeDate(p.Date),
		SetName:       p.SetName,
		CreatorUserID: p.CreatorUserID,
		CreatorName:   s.creatorName(p.CreatorUserID),
		Board:         board,
		Questions:     []models.DailyQuestion{},
		Max:           DailyMaxQuestions,
		Status:        dailyStatusNotStarted,
		NextRollover:  NextRollover(s.now()),
	}
	if a == nil {
		return v, nil
	}
	qs, err := decodeQuestions(a)
	if err != nil {
		return DailyStateView{}, err
	}
	v.Questions = qs
	v.Used, _ = countUsage(qs)
	v.Status = a.Status
	if a.Status == dailyStatusInProgress && len(qs) == 0 {
		// Created but untouched (e.g. the first question's AI call failed).
		v.Status = dailyStatusNotStarted
	}
	v.GuessCharacterID = a.GuessCharacterID
	v.Score = a.Score
	if a.Status == dailyStatusWon || a.Status == dailyStatusLost {
		if h := findCharacter(p, p.HiddenCharacterID); h != nil {
			v.Hidden = &DailyCharacterView{ID: h.ID, Name: h.Name, Image: h.Image}
		}
	}
	return v, nil
}

// State returns today's puzzle and the user's attempt (not created if absent).
func (s *DailyGameService) State(userID uuid.UUID) (DailyStateView, error) {
	p, err := s.Puzzles.Today()
	if err != nil {
		return DailyStateView{}, err
	}
	a, err := s.findAttempt(p.ID, userID)
	if err != nil {
		return DailyStateView{}, err
	}
	return s.buildState(p, a)
}

func (s *DailyGameService) cachedVerdict(db *gorm.DB, puzzleID uuid.UUID, norm string) (string, bool, error) {
	var rows []models.DailyAnswer
	err := db.Where("puzzle_id = ? AND normalized_question = ?", puzzleID, norm).Limit(1).Find(&rows).Error
	if err != nil {
		return "", false, err
	}
	if len(rows) == 0 {
		return "", false, nil
	}
	return rows[0].Verdict, true, nil
}

// askAI reserves budget, calls the model, and stores the verdict in the
// cache. It returns the stored (possibly concurrently written) verdict.
func (s *DailyGameService) askAI(ctx context.Context, p *models.DailyPuzzle, ip, question, norm string) (string, error) {
	hidden := findCharacter(p, p.HiddenCharacterID)
	if hidden == nil {
		return "", errors.New("daily: hidden character missing from board")
	}
	if s.Budget != nil {
		if err := s.Budget.Reserve(ctx, ip); err != nil {
			return "", fmt.Errorf("%w: %w", ErrAIUnavailable, err)
		}
	}
	verdict, usage, err := s.AI.Answer(ctx, AISubject{ImageURL: hidden.Image, Name: hidden.Name, SetName: p.SetName}, question)
	if s.Budget != nil && (usage.InputTokens != 0 || usage.OutputTokens != 0) {
		if uerr := s.Budget.RecordUsage(normalizeDate(p.Date), usage); uerr != nil {
			log.Printf("daily: record AI usage: %v", uerr)
		}
	}
	if err != nil {
		if s.Budget != nil && usage.InputTokens == 0 && usage.OutputTokens == 0 {
			// Nothing was billed (transport error, missing key, image fetch
			// failure): give the reserved call back. Use a fresh context so
			// a cancelled request still releases.
			if rerr := s.Budget.Release(context.WithoutCancel(ctx), ip); rerr != nil {
				log.Printf("daily: release AI budget: %v", rerr)
			}
		}
		return "", fmt.Errorf("%w: %w", ErrAIUnavailable, err)
	}
	if !isVerdict(verdict) {
		return "", fmt.Errorf("%w: %w", ErrAIUnavailable, ErrBadAIOutput)
	}

	err = s.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.DailyAnswer{
		PuzzleID:           p.ID,
		NormalizedQuestion: norm,
		Verdict:            verdict,
	}).Error
	if err != nil {
		return "", err
	}
	stored, ok, err := s.cachedVerdict(s.DB, p.ID, norm)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errors.New("daily: cached verdict missing after insert")
	}
	return stored, nil
}

// Ask records one question on today's attempt. The row lock is never held
// across the AI call: limits are checked, the lock released, the AI called,
// then the row re-locked and limits re-checked before appending.
// checkPuzzleID returns ErrPuzzleChanged when the client sent a puzzle id
// that isn't today's. uuid.Nil (old clients) skips the check.
func checkPuzzleID(p *models.DailyPuzzle, clientPuzzleID uuid.UUID) error {
	if clientPuzzleID != uuid.Nil && clientPuzzleID != p.ID {
		return ErrPuzzleChanged
	}
	return nil
}

// Ask is AskPuzzle without the stale-page check.
func (s *DailyGameService) Ask(ctx context.Context, userID uuid.UUID, ip, question string) (DailyAskResult, error) {
	return s.AskPuzzle(ctx, userID, ip, question, uuid.Nil)
}

// AskPuzzle asks a question about today's puzzle. clientPuzzleID is the
// puzzle the client is showing; if it isn't today's, nothing is recorded and
// ErrPuzzleChanged is returned.
func (s *DailyGameService) AskPuzzle(ctx context.Context, userID uuid.UUID, ip, question string, clientPuzzleID uuid.UUID) (DailyAskResult, error) {
	p, err := s.Puzzles.Today()
	if err != nil {
		return DailyAskResult{}, err
	}
	if err := checkPuzzleID(p, clientPuzzleID); err != nil {
		return DailyAskResult{}, err
	}

	var (
		trimmed string
		norm    string
		verdict string
		hit     bool
		a       *models.DailyAttempt
	)

	// Phase 1: lock, validate, check cache; on a hit, append right away.
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		var err error
		a, err = s.lockAttempt(tx, p.ID, userID)
		if err != nil {
			return err
		}
		qs, err := decodeQuestions(a)
		if err != nil {
			return err
		}
		if err := checkOpen(a, qs); err != nil {
			return err
		}
		trimmed, err = ValidateQuestion(question)
		if err != nil {
			return err
		}
		norm = NormalizeQuestion(trimmed)
		verdict, hit, err = s.cachedVerdict(tx, p.ID, norm)
		if err != nil {
			return err
		}
		if !hit {
			// At the invalid cap, a cache miss might come back invalid and
			// could not be recorded anyway: don't spend an AI call on it.
			if _, invalid := countUsage(qs); invalid >= DailyMaxInvalid {
				return ErrTooManyInvalid
			}
			return nil
		}
		return appendLocked(tx, a, trimmed, verdict)
	})
	if err != nil {
		return DailyAskResult{}, err
	}

	if !hit {
		// Lock released; call the AI outside any transaction.
		verdict, err = s.askAI(ctx, p, ip, trimmed, norm)
		if err != nil {
			return DailyAskResult{}, err
		}
		// Phase 2: re-lock and re-check limits before appending.
		err = s.DB.Transaction(func(tx *gorm.DB) error {
			var err error
			a, err = s.lockAttempt(tx, p.ID, userID)
			if err != nil {
				return err
			}
			return appendLocked(tx, a, trimmed, verdict)
		})
		if err != nil {
			return DailyAskResult{}, err
		}
	}

	state, err := s.buildState(p, a)
	if err != nil {
		return DailyAskResult{}, err
	}
	res := DailyAskResult{
		Verdict: verdict,
		Counted: verdict != models.VerdictInvalid,
		State:   state,
	}
	if verdict == models.VerdictInvalid {
		res.Message = DailyInvalidMessage
	}
	return res, nil
}

// Guess is GuessPuzzle without the stale-page check.
func (s *DailyGameService) Guess(userID uuid.UUID, characterID uuid.UUID) (DailyStateView, error) {
	return s.GuessPuzzle(userID, characterID, uuid.Nil)
}

// GuessPuzzle finishes today's attempt with the given character. A
// clientPuzzleID that isn't today's returns ErrPuzzleChanged.
func (s *DailyGameService) GuessPuzzle(userID uuid.UUID, characterID uuid.UUID, clientPuzzleID uuid.UUID) (DailyStateView, error) {
	p, err := s.Puzzles.Today()
	if err != nil {
		return DailyStateView{}, err
	}
	if err := checkPuzzleID(p, clientPuzzleID); err != nil {
		return DailyStateView{}, err
	}
	var a *models.DailyAttempt
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		var err error
		a, err = s.lockAttempt(tx, p.ID, userID)
		if err != nil {
			return err
		}
		if a.Status != dailyStatusInProgress {
			return ErrAttemptFinished
		}
		if findCharacter(p, characterID) == nil {
			return ErrNotOnBoard
		}
		qs, err := decodeQuestions(a)
		if err != nil {
			return err
		}
		used, _ := countUsage(qs)

		status := dailyStatusLost
		var score *int
		if characterID == p.HiddenCharacterID {
			status = dailyStatusWon
			score = &used
		}
		var scoreArg any // NULL on a loss
		if score != nil {
			scoreArg = *score
		}
		finished := s.now()
		guess := characterID
		err = tx.Exec(`UPDATE daily_attempts
			SET status = ?, score = ?, guess_character_id = ?, finished_at = ?
			WHERE id = ?`, status, scoreArg, guess, finished, a.ID).Error
		if err != nil {
			return err
		}
		a.Status = status
		a.Score = score
		a.GuessCharacterID = &guess
		a.FinishedAt = &finished
		return nil
	})
	if err != nil {
		return DailyStateView{}, err
	}
	return s.buildState(p, a)
}

// Stats computes played/wins/streaks/distribution from finished attempts.
func (s *DailyGameService) Stats(userID uuid.UUID) (DailyStatsView, error) {
	type row struct {
		Date   string
		Status string
		Score  *int
	}
	var rows []row
	err := s.DB.Raw(`
		SELECT TO_CHAR(dp.date, 'YYYY-MM-DD') AS date, da.status AS status, da.score AS score
		FROM daily_attempts da
		JOIN daily_puzzles dp ON dp.id = da.puzzle_id
		WHERE da.user_id = ? AND da.status IN (?, ?)
		ORDER BY dp.date ASC`, userID, dailyStatusWon, dailyStatusLost).Scan(&rows).Error
	if err != nil {
		return DailyStatsView{}, err
	}

	v := DailyStatsView{Distribution: map[string]int{"X": 0}}
	for i := 1; i <= DailyMaxQuestions; i++ {
		v.Distribution[strconv.Itoa(i)] = 0
	}

	won := map[string]bool{} // date -> won
	run := 0
	prev := ""
	for _, r := range rows {
		date := normalizeDate(r.Date)
		v.Played++
		v.Distribution[distributionBucket(r.Status, r.Score)]++
		if r.Status == dailyStatusWon {
			v.Wins++
			if run > 0 && prev != "" && addDays(prev, 1) == date {
				run++
			} else {
				run = 1
			}
			if run > v.MaxStreak {
				v.MaxStreak = run
			}
			won[date] = true
		} else {
			run = 0
			won[date] = false
		}
		prev = date
	}

	d := DailyDate(s.now())
	if _, ok := won[d]; !ok {
		d = addDays(d, -1) // today not played yet: streak may end yesterday
	}
	for won[d] {
		v.CurrentStreak++
		d = addDays(d, -1)
	}
	return v, nil
}

// distributionBucket maps a finished attempt to its distribution key: "X"
// for a loss, otherwise the score clamped to 1..DailyMaxQuestions (a
// zero-question win is bucketed with 1). Shared by player stats and the
// admin history so both bucket identically.
func distributionBucket(status string, score *int) string {
	if status != dailyStatusWon {
		return "X"
	}
	n := 1
	if score != nil {
		n = *score
	}
	if n < 1 {
		n = 1
	}
	if n > DailyMaxQuestions {
		n = DailyMaxQuestions
	}
	return strconv.Itoa(n)
}

// addDays shifts a YYYY-MM-DD date by n days ("" if unparseable).
func addDays(date string, n int) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 0, n).Format("2006-01-02")
}
