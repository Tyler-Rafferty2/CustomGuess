package services

import (
	"errors"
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
)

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
	chars := dailyCharacters(set)
	s.shuffle(len(chars), func(i, j int) { chars[i], chars[j] = chars[j], chars[i] })
	if len(chars) < dailyBoardSize {
		return nil, ErrSetTooSmall
	}
	k := dailyBoardSize
	chars = chars[:k]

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
	hidden := snap[s.intn(k)].ID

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
	if err := s.requireFuture(date); err != nil {
		return nil, err
	}
	set, err := s.loadSchedulableSet(setID)
	if err != nil {
		return nil, err
	}

	err = s.DB.Transaction(func(tx *gorm.DB) error {
		if err := deletePuzzleByDate(tx, date); err != nil {
			return err
		}
		p, err := s.buildPuzzle(tx, set, date, dailySourceSched)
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

// loadSchedulableSet loads setID with its characters and checks the schedule
// rules: public and unreported (or owned by DAILY_OWNER_USER_ID), with at
// least dailyMinSetSize eligible characters.
func (s *DailyPuzzleService) loadSchedulableSet(setID uuid.UUID) (*models.CharacterSet, error) {
	var set models.CharacterSet
	if err := s.DB.Preload("Characters").First(&set, "id = ?", setID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSetNotSchedulable
		}
		return nil, err
	}
	owned := s.OwnerUserID != uuid.Nil && set.UserID == s.OwnerUserID
	if !(set.Public && set.ReportCount == 0) && !owned {
		return nil, ErrSetNotSchedulable
	}
	if len(dailyCharacters(&set)) < dailyMinSetSize {
		return nil, ErrSetTooSmall
	}
	return &set, nil
}

// ReplaceToday rebuilds today's puzzle. A nil setID re-rolls from today's
// current source set; otherwise setID must pass the Schedule rules. Today's
// attempts, cached answers, answer flags and characters are deleted in the
// same transaction; the puzzle number is unchanged and daily_ai_usages is kept.
// With no puzzle yet today, a nil setID returns gorm.ErrRecordNotFound.
func (s *DailyPuzzleService) ReplaceToday(setID *uuid.UUID) (*models.DailyPuzzle, error) {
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
	} else {
		source = existing.Source
		if existing.SourceSetID == nil {
			return nil, ErrSourceSetGone
		}
		var src models.CharacterSet
		if err := s.DB.Preload("Characters").First(&src, "id = ?", *existing.SourceSetID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrSourceSetGone
			}
			return nil, err
		}
		if len(dailyCharacters(&src)) < dailyMinSetSize {
			return nil, ErrSetTooSmall
		}
		set = &src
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
		p, err := s.buildPuzzle(tx, set, date, source)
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
	if existing.SourceSetID == nil {
		return nil, ErrSourceSetGone
	}
	var set models.CharacterSet
	if err := s.DB.Preload("Characters").First(&set, "id = ?", *existing.SourceSetID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSourceSetGone
		}
		return nil, err
	}
	if len(dailyCharacters(&set)) < dailyMinSetSize {
		return nil, ErrSetTooSmall
	}
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		if err := deletePuzzleByDate(tx, date); err != nil {
			return err
		}
		p, err := s.buildPuzzle(tx, &set, date, existing.Source)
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
