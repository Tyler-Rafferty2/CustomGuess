package services

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/tyler-rafferty2/GuessWho/internal/config"
	"github.com/tyler-rafferty2/GuessWho/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// Every daily board has exactly dailyBoardSize faces, so a set needs at
	// least that many eligible characters.
	dailyBoardSize   = 12
	dailyMinSetSize  = dailyBoardSize
	dailyRecentDays  = 60
	dailySourceAuto  = "auto"
	dailySourceSched = "scheduled"
)

var (
	ErrPastDate          = errors.New("can only change future puzzles")
	ErrSetNotSchedulable = errors.New("set must be public and unreported, or yours")
	ErrSetTooSmall       = errors.New("set needs at least 12 characters")
	ErrNoEligibleSet     = errors.New("no eligible set for the daily puzzle")
	ErrSourceSetGone     = errors.New("source set no longer exists")
	ErrBeforeLaunch      = errors.New("the daily puzzle has not launched yet")
	ErrBadPick           = errors.New("invalid face pick")
)

// BoardPick is the admin's hand-picked faces for a board. Picked characters
// are always on the board; the rest are filled at random from the set's other
// eligible characters. HiddenID, if set, must be one of CharacterIDs; if nil
// the secret is random among the final board.
type BoardPick struct {
	CharacterIDs []uuid.UUID
	HiddenID     *uuid.UUID
}

func (p *BoardPick) empty() bool {
	return p == nil || (len(p.CharacterIDs) == 0 && p.HiddenID == nil)
}

func badPick(msg string) error { return fmt.Errorf("%w: %s", ErrBadPick, msg) }

// validatePick checks pick against set: picked ids must be unique, in the
// set, eligible (R2 image) and at most dailyBoardSize; the hidden id must be
// among them.
func validatePick(set *models.CharacterSet, pick *BoardPick) error {
	if pick.empty() {
		return nil
	}
	if len(pick.CharacterIDs) > dailyBoardSize {
		return badPick(fmt.Sprintf("pick at most %d faces", dailyBoardSize))
	}
	inSet := make(map[uuid.UUID]models.Character, len(set.Characters))
	for _, c := range set.Characters {
		inSet[c.ID] = c
	}
	seen := make(map[uuid.UUID]bool, len(pick.CharacterIDs))
	for _, id := range pick.CharacterIDs {
		if seen[id] {
			return badPick("a face is picked twice")
		}
		seen[id] = true
		c, ok := inSet[id]
		if !ok {
			return badPick("a picked face is not in this set")
		}
		if !hasDailyImage(c) {
			return badPick(fmt.Sprintf("%q has no hosted image and can't be used", c.Name))
		}
	}
	if pick.HiddenID != nil && !seen[*pick.HiddenID] {
		return badPick("the secret must be one of the picked faces")
	}
	return nil
}

// DailyPuzzleService builds, schedules and serves daily puzzles.
type DailyPuzzleService struct {
	DB          *gorm.DB
	Rand        *rand.Rand // nil uses the math/rand/v2 global functions
	OwnerUserID uuid.UUID  // uuid.Nil if unset
	Now         func() time.Time

	mu sync.Mutex // guards Rand
}

// NewDailyPuzzleService reads DAILY_OWNER_USER_ID from the environment.
func NewDailyPuzzleService(db *gorm.DB) *DailyPuzzleService {
	s := &DailyPuzzleService{DB: db, Now: time.Now}
	if id, err := uuid.Parse(os.Getenv("DAILY_OWNER_USER_ID")); err == nil {
		s.OwnerUserID = id
	}
	return s
}

func (s *DailyPuzzleService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *DailyPuzzleService) today() string { return DailyDate(s.now()) }

func (s *DailyPuzzleService) intn(n int) int {
	if s.Rand == nil {
		return rand.IntN(n)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Rand.IntN(n)
}

func (s *DailyPuzzleService) shuffle(n int, swap func(i, j int)) {
	if s.Rand == nil {
		rand.Shuffle(n, swap)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Rand.Shuffle(n, swap)
}

// normalizeDate trims a date scanned from Postgres (which may come back as
// "2026-12-01T00:00:00Z") to YYYY-MM-DD.
func normalizeDate(d string) string {
	if len(d) > 10 {
		return d[:10]
	}
	return d
}

func normalizePuzzle(p *models.DailyPuzzle) {
	p.Date = normalizeDate(p.Date)
}

// dailyImagePrefix is the only image origin the daily puzzle uses: the AI
// fetches the hidden character's image, so empty or foreign URLs would make
// every question fail all day.
var dailyImagePrefix = config.R2PublicURL + "/"

func hasDailyImage(c models.Character) bool {
	return strings.HasPrefix(c.Image, dailyImagePrefix)
}

// dailyCharacters returns the set's characters that have an R2-hosted image.
func dailyCharacters(set *models.CharacterSet) []models.Character {
	out := make([]models.Character, 0, len(set.Characters))
	for _, c := range set.Characters {
		if hasDailyImage(c) {
			out = append(out, c)
		}
	}
	return out
}

func (s *DailyPuzzleService) preloadChars(db *gorm.DB) *gorm.DB {
	return db.Preload("Characters", func(tx *gorm.DB) *gorm.DB {
		return tx.Order("position ASC")
	})
}

// buildPuzzle snapshots a random board from set and inserts the puzzle row
// (ON CONFLICT (date) DO NOTHING) and then its characters, only if the puzzle
// row was actually inserted. It returns (nil, nil) when another writer already
// holds the date.
func (s *DailyPuzzleService) buildPuzzle(tx *gorm.DB, set *models.CharacterSet, date, source string) (*models.DailyPuzzle, error) {
	return s.buildPuzzlePicked(tx, set, date, source, nil)
}

// buildPuzzlePicked is buildPuzzle with optional hand-picked faces and secret
// (see BoardPick). Board positions are shuffled either way.
func (s *DailyPuzzleService) buildPuzzlePicked(tx *gorm.DB, set *models.CharacterSet, date, source string, pick *BoardPick) (*models.DailyPuzzle, error) {
	if err := validatePick(set, pick); err != nil {
		return nil, err
	}
	chars := dailyCharacters(set)
	k := dailyBoardSize
	if pick.empty() {
		s.shuffle(len(chars), func(i, j int) { chars[i], chars[j] = chars[j], chars[i] })
		if len(chars) < k {
			return nil, ErrSetTooSmall
		}
		chars = chars[:k]
	} else {
		if len(chars) < k {
			return nil, ErrSetTooSmall
		}
		byID := make(map[uuid.UUID]models.Character, len(chars))
		for _, c := range chars {
			byID[c.ID] = c
		}
		picked := make(map[uuid.UUID]bool, len(pick.CharacterIDs))
		board := make([]models.Character, 0, k)
		for _, id := range pick.CharacterIDs {
			picked[id] = true
			board = append(board, byID[id])
		}
		rest := make([]models.Character, 0, len(chars))
		for _, c := range chars {
			if !picked[c.ID] {
				rest = append(rest, c)
			}
		}
		s.shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
		board = append(board, rest[:k-len(board)]...)
		s.shuffle(len(board), func(i, j int) { board[i], board[j] = board[j], board[i] })
		chars = board
	}

	puzzleID := uuid.New()
	snap := make([]models.DailyPuzzleCharacter, k)
	for i, c := range chars {
		snap[i] = models.DailyPuzzleCharacter{
			ID:       uuid.New(),
			PuzzleID: puzzleID,
			Name:     c.Name,
			Image:    c.Image,
			Position: i,
		}
	}
	var hidden uuid.UUID
	if !pick.empty() && pick.HiddenID != nil {
		for i, c := range chars {
			if c.ID == *pick.HiddenID {
				hidden = snap[i].ID
			}
		}
	}
	if hidden == uuid.Nil {
		hidden = snap[s.intn(k)].ID
	}

	setID := set.ID
	creator := set.UserID
	p := &models.DailyPuzzle{
		ID:                puzzleID,
		Date:              date,
		Number:            PuzzleNumber(date),
		SourceSetID:       &setID,
		SetName:           set.Name,
		CreatorUserID:     &creator,
		HiddenCharacterID: hidden,
		Source:            source,
	}
	res := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "date"}}, DoNothing: true}).
		Omit("Characters").Create(p)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected != 1 {
		return nil, nil
	}
	if err := tx.Create(&snap).Error; err != nil {
		return nil, err
	}
	p.Characters = snap
	return p, nil
}

func (s *DailyPuzzleService) getByDate(date string) (*models.DailyPuzzle, error) {
	var p models.DailyPuzzle
	if err := s.preloadChars(s.DB).Where("date = ?", date).First(&p).Error; err != nil {
		return nil, err
	}
	normalizePuzzle(&p)
	return &p, nil
}

// Today returns today's puzzle, auto-building one if none exists. Before
// DAILY_LAUNCH_DATE it returns ErrBeforeLaunch, so pre-launch days don't all
// become puzzle #1.
func (s *DailyPuzzleService) Today() (*models.DailyPuzzle, error) {
	date := s.today()
	if date < DailyLaunchDate() {
		return nil, ErrBeforeLaunch
	}
	p, err := s.getByDate(date)
	if err == nil {
		return p, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	set, err := s.pickEligibleSet(date)
	if err != nil {
		return nil, err
	}
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		_, err := s.buildPuzzle(tx, set, date, dailySourceAuto)
		return err
	})
	if err != nil {
		return nil, err
	}
	// Re-read so concurrent callers converge on the winning row.
	return s.getByDate(date)
}

// pickEligibleSet chooses a public, unreported set with enough characters that
// was not a puzzle source in the last 60 days, weighted by play_count + 1.
func (s *DailyPuzzleService) pickEligibleSet(date string) (*models.CharacterSet, error) {
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return nil, err
	}
	cutoff := d.AddDate(0, 0, -dailyRecentDays).Format("2006-01-02")

	type cand struct {
		ID        uuid.UUID
		PlayCount int
		LastUsed  *string
	}
	var all []cand
	err = s.DB.Raw(`
		SELECT cs.id AS id, cs.play_count AS play_count,
		       (SELECT TO_CHAR(MAX(dp.date), 'YYYY-MM-DD') FROM daily_puzzles dp
		        WHERE dp.source_set_id = cs.id) AS last_used
		FROM character_sets cs
		WHERE cs.public = true
		  AND cs.report_count = 0
		  AND (SELECT COUNT(*) FROM characters c
		       WHERE c.set_id = cs.id AND starts_with(c.image, ?)) >= ?`,
		dailyImagePrefix, dailyMinSetSize).Scan(&all).Error
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, ErrNoEligibleSet
	}

	var cands []cand
	for _, c := range all {
		if c.LastUsed == nil || *c.LastUsed < cutoff {
			cands = append(cands, c)
		}
	}
	if len(cands) == 0 {
		// Everything was used recently: fall back to the least recently used.
		oldest := all[0]
		for _, c := range all[1:] {
			if *c.LastUsed < *oldest.LastUsed {
				oldest = c
			}
		}
		cands = []cand{oldest}
	}

	total := 0
	for _, c := range cands {
		w := c.PlayCount
		if w < 0 {
			w = 0
		}
		total += w + 1
	}
	r := s.intn(total)
	chosen := cands[len(cands)-1].ID
	for _, c := range cands {
		w := c.PlayCount
		if w < 0 {
			w = 0
		}
		w++
		if r < w {
			chosen = c.ID
			break
		}
		r -= w
	}

	var set models.CharacterSet
	if err := s.DB.Preload("Characters").First(&set, "id = ?", chosen).Error; err != nil {
		return nil, err
	}
	return &set, nil
}

func (s *DailyPuzzleService) requireFuture(date string) error {
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return errors.New("invalid date, expected YYYY-MM-DD")
	}
	if date <= s.today() {
		return ErrPastDate
	}
	return nil
}

// Schedule replaces the puzzle for a future date with one built from setID.
func (s *DailyPuzzleService) Schedule(date string, setID uuid.UUID) (*models.DailyPuzzle, error) {
	return s.SchedulePicked(date, setID, nil)
}

// SchedulePicked is Schedule with optional hand-picked faces (see BoardPick).
func (s *DailyPuzzleService) SchedulePicked(date string, setID uuid.UUID, pick *BoardPick) (*models.DailyPuzzle, error) {
	if err := s.requireFuture(date); err != nil {
		return nil, err
	}
	set, err := s.loadSchedulableSet(setID)
	if err != nil {
		return nil, err
	}
	if err := validatePick(set, pick); err != nil {
		return nil, err
	}

	err = s.DB.Transaction(func(tx *gorm.DB) error {
		if err := deletePuzzleByDate(tx, date); err != nil {
			return err
		}
		p, err := s.buildPuzzlePicked(tx, set, date, dailySourceSched, pick)
		if err != nil {
			return err
		}
		if p == nil {
			return errors.New("puzzle for that date was created concurrently, try again")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.getByDate(date)
}

func (s *DailyPuzzleService) loadSet(setID uuid.UUID) (*models.CharacterSet, error) {
	var set models.CharacterSet
	if err := s.DB.Preload("Characters").First(&set, "id = ?", setID).Error; err != nil {
		return nil, err
	}
	return &set, nil
}

// checkSchedulable applies the schedule rules: public and unreported (or
// owned by DAILY_OWNER_USER_ID), with at least dailyMinSetSize eligible
// characters.
func (s *DailyPuzzleService) checkSchedulable(set *models.CharacterSet) error {
	owned := s.OwnerUserID != uuid.Nil && set.UserID == s.OwnerUserID
	if !(set.Public && set.ReportCount == 0) && !owned {
		return ErrSetNotSchedulable
	}
	if len(dailyCharacters(set)) < dailyMinSetSize {
		return ErrSetTooSmall
	}
	return nil
}

// loadSchedulableSet loads setID with its characters and checks the schedule
// rules. A missing set is ErrSetNotSchedulable.
func (s *DailyPuzzleService) loadSchedulableSet(setID uuid.UUID) (*models.CharacterSet, error) {
	set, err := s.loadSet(setID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSetNotSchedulable
		}
		return nil, err
	}
	if err := s.checkSchedulable(set); err != nil {
		return nil, err
	}
	return set, nil
}

// loadSourceSet loads a puzzle's source set for a re-roll. A missing set is
// ErrSourceSetGone; the schedule rules are re-checked so a set that has since
// been reported or made private can't be re-rolled back in.
func (s *DailyPuzzleService) loadSourceSet(setID *uuid.UUID) (*models.CharacterSet, error) {
	if setID == nil {
		return nil, ErrSourceSetGone
	}
	set, err := s.loadSet(*setID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSourceSetGone
		}
		return nil, err
	}
	if err := s.checkSchedulable(set); err != nil {
		return nil, err
	}
	return set, nil
}

// SetDailyCharacters returns a set and its daily-eligible characters (R2
// images), for the admin face picker. It does not check the
// schedule rules. A missing set is gorm.ErrRecordNotFound.
func (s *DailyPuzzleService) SetDailyCharacters(setID uuid.UUID) (*models.CharacterSet, []models.Character, error) {
	set, err := s.loadSet(setID)
	if err != nil {
		return nil, nil, err
	}
	return set, dailyCharacters(set), nil
}

// ReplaceToday rebuilds today's puzzle. A nil setID re-rolls from today's
// current source set; otherwise setID must pass the Schedule rules. Today's
// attempts, cached answers, answer flags and characters are deleted in the
// same transaction; the puzzle number is unchanged and daily_ai_usages is kept.
// With no puzzle yet today, a nil setID returns gorm.ErrRecordNotFound.
func (s *DailyPuzzleService) ReplaceToday(setID *uuid.UUID) (*models.DailyPuzzle, error) {
	return s.ReplaceTodayPicked(setID, nil)
}

// ReplaceTodayPicked is ReplaceToday with optional hand-picked faces (see
// BoardPick). Picks need a setID: a re-roll is always fully random.
func (s *DailyPuzzleService) ReplaceTodayPicked(setID *uuid.UUID, pick *BoardPick) (*models.DailyPuzzle, error) {
	if setID == nil && !pick.empty() {
		return nil, badPick("choose a set to pick faces")
	}
	date := s.today()
	existing, err := s.getByDate(date)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if existing == nil {
		if setID == nil {
			return nil, gorm.ErrRecordNotFound
		}
		if date < DailyLaunchDate() {
			return nil, ErrBeforeLaunch
		}
	}

	var set *models.CharacterSet
	source := dailySourceSched
	if setID != nil {
		if set, err = s.loadSchedulableSet(*setID); err != nil {
			return nil, err
		}
		if err := validatePick(set, pick); err != nil {
			return nil, err
		}
	} else {
		source = existing.Source
		if set, err = s.loadSourceSet(existing.SourceSetID); err != nil {
			return nil, err
		}
	}

	err = s.DB.Transaction(func(tx *gorm.DB) error {
		var ids []uuid.UUID
		if err := tx.Model(&models.DailyPuzzle{}).Where("date = ?", date).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) > 0 {
			for _, m := range []any{&models.DailyAttempt{}, &models.DailyAnswer{}, &models.DailyAnswerFlag{}} {
				if err := tx.Where("puzzle_id IN ?", ids).Delete(m).Error; err != nil {
					return err
				}
			}
		}
		if err := deletePuzzleByDate(tx, date); err != nil {
			return err
		}
		p, err := s.buildPuzzlePicked(tx, set, date, source, pick)
		if err != nil {
			return err
		}
		if p == nil {
			return errors.New("puzzle for today was created concurrently, try again")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.getByDate(date)
}

// TodayAttemptCount returns how many attempts exist for today's puzzle (0 if
// there is no puzzle yet).
func (s *DailyPuzzleService) TodayAttemptCount() (int64, error) {
	var n int64
	err := s.DB.Model(&models.DailyAttempt{}).
		Where("puzzle_id IN (?)", s.DB.Model(&models.DailyPuzzle{}).Select("id").Where("date = ?", s.today())).
		Count(&n).Error
	return n, err
}

func deletePuzzleByDate(tx *gorm.DB, date string) error {
	var ids []uuid.UUID
	if err := tx.Model(&models.DailyPuzzle{}).Where("date = ?", date).Pluck("id", &ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	if err := tx.Where("puzzle_id IN ?", ids).Delete(&models.DailyPuzzleCharacter{}).Error; err != nil {
		return err
	}
	return tx.Where("id IN ?", ids).Delete(&models.DailyPuzzle{}).Error
}

// Clear removes the puzzle for a future date (Today will auto-pick later).
func (s *DailyPuzzleService) Clear(date string) error {
	if err := s.requireFuture(date); err != nil {
		return err
	}
	return s.DB.Transaction(func(tx *gorm.DB) error {
		return deletePuzzleByDate(tx, date)
	})
}

// Reroll rebuilds a future puzzle from the same source set with a new board.
func (s *DailyPuzzleService) Reroll(date string) (*models.DailyPuzzle, error) {
	if err := s.requireFuture(date); err != nil {
		return nil, err
	}
	existing, err := s.getByDate(date)
	if err != nil {
		return nil, err
	}
	set, err := s.loadSourceSet(existing.SourceSetID)
	if err != nil {
		return nil, err
	}
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		if err := deletePuzzleByDate(tx, date); err != nil {
			return err
		}
		p, err := s.buildPuzzle(tx, set, date, existing.Source)
		if err != nil {
			return err
		}
		if p == nil {
			return errors.New("puzzle for that date was created concurrently, try again")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.getByDate(date)
}

// Upcoming returns puzzles from today through today+days-1, with characters.
func (s *DailyPuzzleService) Upcoming(days int) ([]models.DailyPuzzle, error) {
	if days < 1 {
		return []models.DailyPuzzle{}, nil
	}
	today := s.today()
	d, err := time.Parse("2006-01-02", today)
	if err != nil {
		return nil, err
	}
	end := d.AddDate(0, 0, days-1).Format("2006-01-02")
	var ps []models.DailyPuzzle
	err = s.preloadChars(s.DB).Where("date >= ? AND date <= ?", today, end).Order("date ASC").Find(&ps).Error
	if err != nil {
		return nil, err
	}
	for i := range ps {
		normalizePuzzle(&ps[i])
	}
	return ps, nil
}
