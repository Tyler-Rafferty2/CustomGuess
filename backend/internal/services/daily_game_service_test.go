package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/tyler-rafferty2/GuessWho/internal/models"
	"gorm.io/gorm"
)

// fakeAnswerer answers from a normalized-question map. It is goroutine-safe.
type fakeAnswerer struct {
	mu       sync.Mutex
	verdicts map[string]string // NormalizeQuestion(q) -> verdict
	def      string            // verdict when not in map ("no" if empty)
	cycle    []string          // if set, verdict = cycle[calls % len] (ignores map)
	err      error             // returned as-is if set
	badOut   bool              // return ("unclear", usage, ErrBadAIOutput)
	calls    int
	last     AISubject // subject passed on the most recent call
}

func (f *fakeAnswerer) Answer(ctx context.Context, subj AISubject, question string) (string, AIUsage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := f.calls
	f.calls++
	f.last = subj
	usage := AIUsage{InputTokens: 100, OutputTokens: 5}
	if f.err != nil {
		return "", usage, f.err
	}
	if f.badOut {
		return models.VerdictUnclear, usage, ErrBadAIOutput
	}
	if len(f.cycle) > 0 {
		return f.cycle[n%len(f.cycle)], usage, nil
	}
	if v, ok := f.verdicts[NormalizeQuestion(question)]; ok {
		return v, usage, nil
	}
	if f.def != "" {
		return f.def, usage, nil
	}
	return models.VerdictNo, usage, nil
}

func (f *fakeAnswerer) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func newDailyGameTest(t *testing.T, ai Answerer) (*DailyGameService, *models.DailyPuzzle) {
	t.Helper()
	db := openTestDB(t)
	now := func() time.Time { return dailyTestNow }
	seedDailySet(t, db, uuid.New(), "daily", true, 0, 16)
	puzzles := &DailyPuzzleService{DB: db, Now: now}
	p, err := puzzles.Today()
	if err != nil {
		t.Fatalf("seed puzzle: %v", err)
	}
	budget := NewDailyBudget(db, nil)
	budget.GlobalLimit = 100000
	budget.PerIPLimit = 100000
	budget.Now = now
	return &DailyGameService{DB: db, Puzzles: puzzles, AI: ai, Budget: budget, Now: now}, p
}

func mustAsk(t *testing.T, s *DailyGameService, user uuid.UUID, q string) DailyAskResult {
	t.Helper()
	res, err := s.Ask(context.Background(), user, "1.2.3.4", q)
	if err != nil {
		t.Fatalf("ask %q: %v", q, err)
	}
	return res
}

func mustState(t *testing.T, s *DailyGameService, user uuid.UUID) DailyStateView {
	t.Helper()
	st, err := s.State(user)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	return st
}

func wrongCharacter(p *models.DailyPuzzle) uuid.UUID {
	for _, c := range p.Characters {
		if c.ID != p.HiddenCharacterID {
			return c.ID
		}
	}
	return uuid.Nil
}

func TestAsk_PassesSubjectToAI(t *testing.T) {
	ai := &fakeAnswerer{def: models.VerdictYes}
	s, p := newDailyGameTest(t, ai)
	mustAsk(t, s, uuid.New(), "is this country in europe")
	hidden := findCharacter(p, p.HiddenCharacterID)
	if hidden == nil {
		t.Fatal("hidden character missing")
	}
	ai.mu.Lock()
	got := ai.last
	ai.mu.Unlock()
	if got.Name != hidden.Name || got.ImageURL != hidden.Image || got.SetName != p.SetName || got.SetName == "" {
		t.Fatalf("subject = %+v, want name %q image %q set %q", got, hidden.Name, hidden.Image, p.SetName)
	}
}

func TestAsk_CachesAcrossPlayers(t *testing.T) {
	ai := &fakeAnswerer{verdicts: map[string]string{"glasses": models.VerdictYes}}
	s, _ := newDailyGameTest(t, ai)
	a := mustAsk(t, s, uuid.New(), "Glasses?")
	b := mustAsk(t, s, uuid.New(), "glasses")
	if ai.Calls() != 1 {
		t.Fatalf("want 1 AI call, got %d", ai.Calls())
	}
	if a.Verdict != models.VerdictYes || b.Verdict != a.Verdict {
		t.Fatalf("verdicts %q %q", a.Verdict, b.Verdict)
	}
	if b.State.Questions[0].Question != "glasses" {
		t.Fatalf("stored question should be the user's original, got %q", b.State.Questions[0].Question)
	}
}

func TestAsk_ConcurrentSameQuestion(t *testing.T) {
	// Alternate verdicts per call so racing AI calls disagree; everyone
	// must still get the single stored verdict.
	ai := &fakeAnswerer{cycle: []string{models.VerdictYes, models.VerdictNo}}
	s, p := newDailyGameTest(t, ai)

	const n = 5
	verdicts := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res, err := s.Ask(context.Background(), uuid.New(), fmt.Sprintf("10.0.0.%d", i), "Is she wearing a hat?")
			verdicts[i] = res.Verdict
			errs[i] = err
		}(i)
	}
	wg.Wait()
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("goroutine %d: %v", i, errs[i])
		}
	}
	if c := countDailyRows(t, s.DB, &models.DailyAnswer{}, "puzzle_id = ?", p.ID); c != 1 {
		t.Fatalf("want 1 cached answer, got %d", c)
	}
	var stored models.DailyAnswer
	if err := s.DB.Where("puzzle_id = ?", p.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if verdicts[i] != stored.Verdict {
			t.Fatalf("goroutine %d got %q, stored %q", i, verdicts[i], stored.Verdict)
		}
	}
}

func TestAsk_CountingRules(t *testing.T) {
	ai := &fakeAnswerer{verdicts: map[string]string{
		"is it fuzzy":     models.VerdictUnclear,
		"what is my name": models.VerdictInvalid,
	}}
	s, _ := newDailyGameTest(t, ai)
	u := uuid.New()

	r1 := mustAsk(t, s, u, "Is it fuzzy?")
	if r1.Verdict != models.VerdictUnclear || !r1.Counted || r1.State.Used != 1 {
		t.Fatalf("unclear: %+v", r1)
	}
	r2 := mustAsk(t, s, u, "What is my name?")
	if r2.Verdict != models.VerdictInvalid || r2.Counted || r2.State.Used != 1 {
		t.Fatalf("invalid: verdict=%q counted=%v used=%d", r2.Verdict, r2.Counted, r2.State.Used)
	}
	if r2.Message != DailyInvalidMessage {
		t.Fatalf("message %q", r2.Message)
	}
	if len(r2.State.Questions) != 2 || r2.State.Questions[1].Counted {
		t.Fatalf("questions %+v", r2.State.Questions)
	}
	if r2.State.Status != "in_progress" || r2.State.Max != DailyMaxQuestions {
		t.Fatalf("status %q max %d", r2.State.Status, r2.State.Max)
	}
}

func TestAsk_MaxThenMustGuess(t *testing.T) {
	ai := &fakeAnswerer{}
	s, _ := newDailyGameTest(t, ai)
	u := uuid.New()
	for i := 1; i <= DailyMaxQuestions; i++ {
		r := mustAsk(t, s, u, fmt.Sprintf("Question number %d?", i))
		if r.State.Used != i {
			t.Fatalf("after %d asks used=%d", i, r.State.Used)
		}
	}
	calls := ai.Calls()
	if _, err := s.Ask(context.Background(), u, "1.2.3.4", "One more question?"); !errors.Is(err, ErrMustGuess) {
		t.Fatalf("want ErrMustGuess, got %v", err)
	}
	if ai.Calls() != calls {
		t.Fatal("AI was called after the limit")
	}
}

func TestAsk_InvalidCap(t *testing.T) {
	ai := &fakeAnswerer{def: models.VerdictInvalid}
	s, _ := newDailyGameTest(t, ai)
	u := uuid.New()
	for i := 1; i <= DailyMaxInvalid; i++ {
		r := mustAsk(t, s, u, fmt.Sprintf("Spell letter %d", i))
		if r.Verdict != models.VerdictInvalid || r.State.Used != 0 {
			t.Fatalf("invalid %d: %+v", i, r)
		}
	}
	callsBefore := ai.Calls()
	if _, err := s.Ask(context.Background(), u, "1.2.3.4", "Spell letter 16"); !errors.Is(err, ErrTooManyInvalid) {
		t.Fatalf("want ErrTooManyInvalid, got %v", err)
	}
	if ai.Calls() != callsBefore {
		t.Fatalf("AI called on a cache miss at the invalid cap: %d -> %d", callsBefore, ai.Calls())
	}
	// A cached valid verdict is still accepted at the invalid cap.
	ai.mu.Lock()
	ai.verdicts = map[string]string{"glasses": models.VerdictYes}
	ai.mu.Unlock()
	mustAsk(t, s, uuid.New(), "glasses") // another player populates the cache
	if r := mustAsk(t, s, u, "Glasses?"); r.Verdict != models.VerdictYes || r.State.Used != 1 {
		t.Fatalf("cached question at invalid cap: %+v", r)
	}
	st := mustState(t, s, u)
	if len(st.Questions) != DailyMaxInvalid+1 {
		t.Fatalf("want %d questions recorded, got %d", DailyMaxInvalid+1, len(st.Questions))
	}
}

// zeroUsageErrAnswerer fails before any tokens are used.
type zeroUsageErrAnswerer struct{}

func (zeroUsageErrAnswerer) Answer(ctx context.Context, subj AISubject, question string) (string, AIUsage, error) {
	return "", AIUsage{}, errors.New("transport down")
}

func TestAsk_ZeroUsageFailureReleasesBudget(t *testing.T) {
	s, _ := newDailyGameTest(t, zeroUsageErrAnswerer{})
	s.Budget.PerIPLimit = 1
	for i := 0; i < 3; i++ {
		_, err := s.Ask(context.Background(), uuid.New(), "1.2.3.4", fmt.Sprintf("Glasses %d?", i))
		if !errors.Is(err, ErrAIUnavailable) || errors.Is(err, ErrIPBudget) {
			t.Fatalf("attempt %d: want transport ErrAIUnavailable (not budget), got %v", i, err)
		}
	}
	u, err := s.Budget.Today()
	if err != nil {
		t.Fatal(err)
	}
	if u.Calls != 0 {
		t.Fatalf("global calls not released: %d", u.Calls)
	}
}

func TestAsk_AIErrorNotCharged(t *testing.T) {
	cases := map[string]*fakeAnswerer{
		"error":      {err: errors.New("boom")},
		"bad output": {badOut: true},
	}
	for name, ai := range cases {
		t.Run(name, func(t *testing.T) {
			s, p := newDailyGameTest(t, ai)
			u := uuid.New()
			_, err := s.Ask(context.Background(), u, "1.2.3.4", "Glasses?")
			if !errors.Is(err, ErrAIUnavailable) {
				t.Fatalf("want ErrAIUnavailable, got %v", err)
			}
			st := mustState(t, s, u)
			if st.Used != 0 || len(st.Questions) != 0 {
				t.Fatalf("attempt changed: used=%d questions=%d", st.Used, len(st.Questions))
			}
			if st.Status != "not_started" {
				t.Fatalf("status %q, want not_started", st.Status)
			}
			if c := countDailyRows(t, s.DB, &models.DailyAnswer{}, "puzzle_id = ?", p.ID); c != 0 {
				t.Fatalf("want no cache rows, got %d", c)
			}
		})
	}
}

func TestAsk_BudgetExceededCacheHitStillWorks(t *testing.T) {
	ai := &fakeAnswerer{verdicts: map[string]string{"glasses": models.VerdictYes}}
	s, _ := newDailyGameTest(t, ai)
	s.Budget.GlobalLimit = 1
	a := uuid.New()

	mustAsk(t, s, a, "Glasses?")
	if _, err := s.Ask(context.Background(), a, "1.2.3.4", "Wearing a hat?"); !errors.Is(err, ErrAIUnavailable) {
		t.Fatalf("want ErrAIUnavailable, got %v", err)
	}
	r := mustAsk(t, s, uuid.New(), "glasses")
	if r.Verdict != models.VerdictYes {
		t.Fatalf("cache hit verdict %q", r.Verdict)
	}
	if ai.Calls() != 1 {
		t.Fatalf("want 1 AI call, got %d", ai.Calls())
	}
}

func TestAsk_LengthValidation(t *testing.T) {
	ai := &fakeAnswerer{}
	s, _ := newDailyGameTest(t, ai)
	u := uuid.New()
	mustAsk(t, s, u, "Glasses?")
	if _, err := s.Ask(context.Background(), u, "1.2.3.4", "hi"); !errors.Is(err, ErrQuestionLength) {
		t.Fatalf("want ErrQuestionLength, got %v", err)
	}
	st := mustState(t, s, u)
	if st.Used != 1 || len(st.Questions) != 1 {
		t.Fatalf("attempt changed: used=%d questions=%d", st.Used, len(st.Questions))
	}
	if ai.Calls() != 1 {
		t.Fatalf("AI called for invalid length: %d calls", ai.Calls())
	}

	// A brand-new user with a too-short question gets no attempt at all.
	fresh := uuid.New()
	if _, err := s.Ask(context.Background(), fresh, "1.2.3.4", "hi"); !errors.Is(err, ErrQuestionLength) {
		t.Fatalf("want ErrQuestionLength, got %v", err)
	}
	if st := mustState(t, s, fresh); st.Status != "not_started" {
		t.Fatalf("status %q, want not_started", st.Status)
	}
}

func TestAsk_FinishedAttempt(t *testing.T) {
	ai := &fakeAnswerer{}
	s, p := newDailyGameTest(t, ai)
	u := uuid.New()
	if _, err := s.Guess(u, p.HiddenCharacterID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ask(context.Background(), u, "1.2.3.4", "Glasses?"); !errors.Is(err, ErrAttemptFinished) {
		t.Fatalf("want ErrAttemptFinished, got %v", err)
	}
}

func TestState_NoHiddenUntilFinished(t *testing.T) {
	ai := &fakeAnswerer{}
	s, p := newDailyGameTest(t, ai)
	u := uuid.New()

	st := mustState(t, s, u)
	if st.Status != "not_started" || st.Hidden != nil {
		t.Fatalf("fresh state: status=%q hidden=%v", st.Status, st.Hidden)
	}
	mustAsk(t, s, u, "Glasses?")
	st = mustState(t, s, u)
	if st.Hidden != nil {
		t.Fatal("hidden leaked before finishing")
	}
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["hidden"]; ok {
		t.Fatalf("hidden key present in JSON: %s", raw)
	}
	if len(st.Board) != len(p.Characters) {
		t.Fatalf("board size %d, want %d", len(st.Board), len(p.Characters))
	}

	st, err = s.Guess(u, p.HiddenCharacterID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Hidden == nil || st.Hidden.ID != p.HiddenCharacterID {
		t.Fatalf("hidden after finish: %+v", st.Hidden)
	}
	st = mustState(t, s, u)
	if st.Hidden == nil || st.Hidden.ID != p.HiddenCharacterID {
		t.Fatalf("hidden in state after finish: %+v", st.Hidden)
	}
}

func TestState_BoardOrderIndependentOfHidden(t *testing.T) {
	ai := &fakeAnswerer{}
	s, p := newDailyGameTest(t, ai)
	u := uuid.New()
	before := mustState(t, s, u)

	// Same characters, different hidden character.
	other := wrongCharacter(p)
	if err := s.DB.Model(&models.DailyPuzzle{}).Where("id = ?", p.ID).Update("hidden_character_id", other).Error; err != nil {
		t.Fatal(err)
	}
	after := mustState(t, s, u)

	if len(before.Board) != len(after.Board) || len(before.Board) == 0 {
		t.Fatalf("board sizes %d vs %d", len(before.Board), len(after.Board))
	}
	for i := range before.Board {
		if before.Board[i].ID != after.Board[i].ID {
			t.Fatalf("board order differs at %d", i)
		}
		if i > 0 && before.Board[i-1].ID.String() >= before.Board[i].ID.String() {
			t.Fatalf("board not sorted by ID at %d", i)
		}
	}
}

func TestGuess_WinLoss(t *testing.T) {
	ai := &fakeAnswerer{}
	s, p := newDailyGameTest(t, ai)
	a := uuid.New()
	for i := 1; i <= 3; i++ {
		mustAsk(t, s, a, fmt.Sprintf("Question number %d?", i))
	}
	st, err := s.Guess(a, p.HiddenCharacterID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != "won" || st.Score == nil || *st.Score != 3 {
		t.Fatalf("win: status=%q score=%v", st.Status, st.Score)
	}
	if st.GuessCharacterID == nil || *st.GuessCharacterID != p.HiddenCharacterID {
		t.Fatalf("guess id %v", st.GuessCharacterID)
	}

	b := uuid.New()
	st, err = s.Guess(b, wrongCharacter(p))
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != "lost" || st.Score != nil {
		t.Fatalf("loss: status=%q score=%v", st.Status, st.Score)
	}
	if st.Hidden == nil || st.Hidden.ID != p.HiddenCharacterID {
		t.Fatalf("hidden not revealed on loss: %+v", st.Hidden)
	}

	if _, err := s.Guess(uuid.New(), uuid.New()); !errors.Is(err, ErrNotOnBoard) {
		t.Fatalf("want ErrNotOnBoard, got %v", err)
	}
	if _, err := s.Guess(a, p.HiddenCharacterID); !errors.Is(err, ErrAttemptFinished) {
		t.Fatalf("want ErrAttemptFinished, got %v", err)
	}
}

// seedFinished inserts a puzzle for date and a finished attempt by user.
func seedFinished(t *testing.T, db *gorm.DB, user uuid.UUID, date string, won bool, score int) {
	t.Helper()
	var p models.DailyPuzzle
	if err := db.Where("date = ?", date).Limit(1).Find(&p).Error; err != nil {
		t.Fatal(err)
	}
	if p.ID == uuid.Nil {
		p = models.DailyPuzzle{Date: date, Number: PuzzleNumber(date), SetName: "s", HiddenCharacterID: uuid.New(), Source: "auto"}
		if err := db.Omit("Characters").Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	status := "lost"
	var sc any // NULL on a loss
	if won {
		status = "won"
		sc = score
	}
	err := db.Exec(`INSERT INTO daily_attempts (id, puzzle_id, user_id, questions, status, score, started_at, finished_at)
		VALUES (?, ?, ?, '[]'::jsonb, ?, ?, ?, ?)`,
		uuid.New(), p.ID, user, status, sc, dailyTestNow, dailyTestNow).Error
	if err != nil {
		t.Fatal(err)
	}
}

func TestStats_Streaks(t *testing.T) {
	s, _ := newDailyGameTest(t, &fakeAnswerer{})
	u := uuid.New()
	seedFinished(t, s.DB, u, "2026-12-06", true, 4)
	seedFinished(t, s.DB, u, "2026-12-07", true, 2)
	seedFinished(t, s.DB, u, "2026-12-08", false, 0)
	seedFinished(t, s.DB, u, "2026-12-09", true, 2)
	seedFinished(t, s.DB, u, "2026-12-10", true, DailyMaxQuestions) // today's puzzle (already seeded)

	// Another user's attempts must not count.
	other := uuid.New()
	seedFinished(t, s.DB, other, "2026-12-09", true, 1)

	st, err := s.Stats(u)
	if err != nil {
		t.Fatal(err)
	}
	if st.Played != 5 || st.Wins != 4 || st.CurrentStreak != 2 || st.MaxStreak != 2 {
		t.Fatalf("stats %+v", st)
	}
	want := map[string]int{"1": 0, "2": 2, "3": 0, "4": 1, "5": 0, "6": 1, "X": 1}
	if len(st.Distribution) != len(want) {
		t.Fatalf("distribution keys %v, want 1..6 + X", st.Distribution)
	}
	for k, v := range want {
		if st.Distribution[k] != v {
			t.Fatalf("distribution[%s]=%d want %d (%v)", k, st.Distribution[k], v, st.Distribution)
		}
	}
}

func TestStats_StreakBrokenByMissedDay(t *testing.T) {
	s, _ := newDailyGameTest(t, &fakeAnswerer{})
	u := uuid.New()
	seedFinished(t, s.DB, u, "2026-12-07", true, 3)
	seedFinished(t, s.DB, u, "2026-12-08", true, 3)
	st, err := s.Stats(u)
	if err != nil {
		t.Fatal(err)
	}
	if st.CurrentStreak != 0 || st.MaxStreak != 2 || st.Played != 2 {
		t.Fatalf("stats %+v", st)
	}

	// A win yesterday (not yet played today) keeps the streak alive.
	v := uuid.New()
	seedFinished(t, s.DB, v, "2026-12-08", true, 3)
	seedFinished(t, s.DB, v, "2026-12-09", true, 3)
	st, err = s.Stats(v)
	if err != nil {
		t.Fatal(err)
	}
	if st.CurrentStreak != 2 {
		t.Fatalf("yesterday streak %+v", st)
	}
}

func TestAskGuess_StalePuzzleID(t *testing.T) {
	ai := &fakeAnswerer{}
	s, p := newDailyGameTest(t, ai)
	u := uuid.New()
	stale := uuid.New()

	if _, err := s.AskPuzzle(context.Background(), u, "1.2.3.4", "Wearing a hat?", stale); !errors.Is(err, ErrPuzzleChanged) {
		t.Fatalf("ask: want ErrPuzzleChanged, got %v", err)
	}
	if _, err := s.GuessPuzzle(u, p.HiddenCharacterID, stale); !errors.Is(err, ErrPuzzleChanged) {
		t.Fatalf("guess: want ErrPuzzleChanged, got %v", err)
	}
	if ai.Calls() != 0 {
		t.Fatalf("AI called %d times", ai.Calls())
	}
	if c := countDailyRows(t, s.DB, &models.DailyAttempt{}, "user_id = ?", u); c != 0 {
		t.Fatalf("attempt created: %d", c)
	}

	// The current id (and uuid.Nil) pass the check.
	if _, err := s.AskPuzzle(context.Background(), u, "1.2.3.4", "Wearing a hat?", p.ID); err != nil {
		t.Fatalf("current id: %v", err)
	}
	if _, err := s.AskPuzzle(context.Background(), u, "1.2.3.4", "Wearing glasses?", uuid.Nil); err != nil {
		t.Fatalf("nil id: %v", err)
	}
}
