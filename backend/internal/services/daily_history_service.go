package services

import (
	"errors"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/tyler-rafferty2/GuessWho/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	historyPageSize    = 30
	historyMaxAttempts = 500
	aiReviewPageSize   = 50
)

var (
	ErrHistoryFuture = errors.New("date is in the future")
	ErrFlagNoAnswer  = errors.New("no answer for that question on this day")
	ErrFlagInvalid   = errors.New("invalid questions can't be flagged")
)

// DailyHistoryService serves admin read views over past daily puzzles.
type DailyHistoryService struct {
	DB  *gorm.DB
	Now func() time.Time
}

func (s *DailyHistoryService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// HistoryRow is one puzzle in the paginated History list.
type HistoryRow struct {
	Date     string  `json:"date"`
	Number   int     `json:"number"`
	SetName  string  `json:"setName"`
	SetKey   string  `json:"setKey"`
	Source   string  `json:"source"`
	Started  int     `json:"started"`
	Finished int     `json:"finished"`
	Wins     int     `json:"wins"`
	WinPct   float64 `json:"winPct"` // percent, 0-100
	AvgScore float64 `json:"avgScore"`
	AICalls  int     `json:"aiCalls"`
	EstUSD   float64 `json:"estUsd"`
}

type DayCharacter struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Image string    `json:"image"`
}

type DayQuestion struct {
	Question   string `json:"question"`
	Normalized string `json:"normalized"`
	Verdict    string `json:"verdict"`
	Asked      int    `json:"asked"`
	Flagged    bool   `json:"flagged"`
}

type DayAttempt struct {
	UserLabel   string                 `json:"userLabel"`
	Guest       bool                   `json:"guest"`
	Status      string                 `json:"status"`
	Score       *int                   `json:"score"`
	DurationSec *int                   `json:"durationSec"`
	Questions   []models.DailyQuestion `json:"questions"`
	GuessName   string                 `json:"guessName"`
}

type DayDetail struct {
	Date          string         `json:"date"`
	Number        int            `json:"number"`
	SetName       string         `json:"setName"`
	SetKey        string         `json:"setKey"`
	Source        string         `json:"source"`
	Board         []DayCharacter `json:"board"`
	HiddenID      uuid.UUID      `json:"hiddenId"`
	Started       int            `json:"started"`
	Finished      int            `json:"finished"`
	Wins          int            `json:"wins"`
	WinPct        float64        `json:"winPct"` // percent, 0-100
	AvgScore      float64        `json:"avgScore"`
	AvgQuestions  float64        `json:"avgQuestions"`
	MedianSec     *int           `json:"medianSec"`
	Distribution  map[string]int `json:"distribution"`
	TopWrongGuess *struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	} `json:"topWrongGuess"`
	Guests        int           `json:"guests"`
	SignedIn      int           `json:"signedIn"`
	AICalls       int           `json:"aiCalls"`
	InputTokens   int64         `json:"inputTokens"`
	OutputTokens  int64         `json:"outputTokens"`
	EstUSD        float64       `json:"estUsd"`
	Questions     []DayQuestion `json:"questions"`
	Attempts      []DayAttempt  `json:"attempts"`
	TotalAttempts int           `json:"totalAttempts"`
}

// DailyEstUSD is the estimated AI spend for a token count.
func DailyEstUSD(in, out int64) float64 {
	return float64(in)/1e6*0.10 + float64(out)/1e6*0.50
}

// historySet returns the display name and group key for a puzzle's set. A
// set that is gone (no id, or the row was deleted) is keyed by its snapshot
// name and labelled "(deleted)".
func historySet(name string, setID *uuid.UUID, exists bool) (string, string) {
	if setID != nil && exists {
		return name, setID.String()
	}
	return name + " (deleted)", "name:" + name
}

func pct(n, d int) float64 {
	if d == 0 {
		return 0
	}
	return float64(n) / float64(d) * 100
}

// List returns one page (30 rows) of puzzles dated today or earlier, newest
// first, with attempt and AI aggregates computed in a single SQL query.
func (s *DailyHistoryService) List(page int) ([]HistoryRow, bool, error) {
	if page < 1 {
		page = 1
	}
	type row struct {
		Date         string     `gorm:"column:date"`
		Number       int        `gorm:"column:number"`
		SetName      string     `gorm:"column:set_name"`
		SourceSetID  *uuid.UUID `gorm:"column:source_set_id"`
		Source       string     `gorm:"column:source"`
		SetExists    bool       `gorm:"column:set_exists"`
		Started      int        `gorm:"column:started"`
		Finished     int        `gorm:"column:finished"`
		Wins         int        `gorm:"column:wins"`
		AvgScore     float64    `gorm:"column:avg_score"`
		AICalls      int        `gorm:"column:ai_calls"`
		InputTokens  int64      `gorm:"column:input_tokens"`
		OutputTokens int64      `gorm:"column:output_tokens"`
	}
	var rows []row
	err := s.DB.Raw(`
		WITH page AS (
			SELECT id, date, number, set_name, source_set_id, source
			FROM daily_puzzles
			WHERE date <= ?::date
			ORDER BY date DESC
			LIMIT ? OFFSET ?
		), agg AS (
			SELECT puzzle_id,
			       COUNT(*) AS started,
			       COUNT(*) FILTER (WHERE status IN (?, ?)) AS finished,
			       COUNT(*) FILTER (WHERE status = ?) AS wins,
			       CAST(AVG(score) FILTER (WHERE status = ?) AS float8) AS avg_score
			FROM daily_attempts
			WHERE puzzle_id IN (SELECT id FROM page)
			GROUP BY puzzle_id
		)
		SELECT TO_CHAR(p.date, 'YYYY-MM-DD') AS date,
		       p.number AS number,
		       p.set_name AS set_name,
		       p.source_set_id AS source_set_id,
		       p.source AS source,
		       (cs.id IS NOT NULL) AS set_exists,
		       COALESCE(a.started, 0) AS started,
		       COALESCE(a.finished, 0) AS finished,
		       COALESCE(a.wins, 0) AS wins,
		       COALESCE(a.avg_score, 0) AS avg_score,
		       COALESCE(u.calls, 0) AS ai_calls,
		       COALESCE(u.input_tokens, 0) AS input_tokens,
		       COALESCE(u.output_tokens, 0) AS output_tokens
		FROM page p
		LEFT JOIN agg a ON a.puzzle_id = p.id
		LEFT JOIN daily_ai_usages u ON u.date = p.date
		LEFT JOIN character_sets cs ON cs.id = p.source_set_id
		ORDER BY p.date DESC`,
		DailyDate(s.now()), historyPageSize+1, (page-1)*historyPageSize,
		dailyStatusWon, dailyStatusLost, dailyStatusWon, dailyStatusWon,
	).Scan(&rows).Error
	if err != nil {
		return nil, false, err
	}

	hasMore := len(rows) > historyPageSize
	if hasMore {
		rows = rows[:historyPageSize]
	}
	out := make([]HistoryRow, 0, len(rows))
	for _, r := range rows {
		name, key := historySet(r.SetName, r.SourceSetID, r.SetExists)
		out = append(out, HistoryRow{
			Date:     normalizeDate(r.Date),
			Number:   r.Number,
			SetName:  name,
			SetKey:   key,
			Source:   r.Source,
			Started:  r.Started,
			Finished: r.Finished,
			Wins:     r.Wins,
			WinPct:   pct(r.Wins, r.Finished),
			AvgScore: r.AvgScore,
			AICalls:  r.AICalls,
			EstUSD:   DailyEstUSD(r.InputTokens, r.OutputTokens),
		})
	}
	return out, hasMore, nil
}

// Day returns the full detail for one past (or today's) puzzle. Stats and
// distinct questions use every attempt; the attempts list is capped at the
// 500 most recent.
func (s *DailyHistoryService) Day(date string) (*DayDetail, error) {
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return nil, errors.New("invalid date, expected YYYY-MM-DD")
	}
	if date > DailyDate(s.now()) {
		return nil, ErrHistoryFuture
	}

	var p models.DailyPuzzle
	err := s.DB.Preload("Characters", func(tx *gorm.DB) *gorm.DB {
		return tx.Order("position ASC")
	}).Where("date = ?::date", date).First(&p).Error
	if err != nil {
		return nil, err
	}

	setExists := false
	if p.SourceSetID != nil {
		var n int64
		if err := s.DB.Model(&models.CharacterSet{}).Where("id = ?", *p.SourceSetID).Count(&n).Error; err != nil {
			return nil, err
		}
		setExists = n > 0
	}
	setName, setKey := historySet(p.SetName, p.SourceSetID, setExists)

	d := &DayDetail{
		Date:         normalizeDate(p.Date),
		Number:       p.Number,
		SetName:      setName,
		SetKey:       setKey,
		Source:       p.Source,
		Board:        make([]DayCharacter, 0, len(p.Characters)),
		HiddenID:     p.HiddenCharacterID,
		Distribution: map[string]int{"X": 0},
		Questions:    []DayQuestion{},
		Attempts:     []DayAttempt{},
	}
	for i := 1; i <= DailyMaxQuestions; i++ {
		d.Distribution[strconv.Itoa(i)] = 0
	}
	names := make(map[uuid.UUID]string, len(p.Characters))
	for _, c := range p.Characters {
		d.Board = append(d.Board, DayCharacter{ID: c.ID, Name: c.Name, Image: c.Image})
		names[c.ID] = c.Name
	}

	// AI usage for the day.
	var usage []models.DailyAIUsage
	if err := s.DB.Where("date = ?::date", date).Limit(1).Find(&usage).Error; err != nil {
		return nil, err
	}
	if len(usage) > 0 {
		d.AICalls = usage[0].Calls
		d.InputTokens = usage[0].InputTokens
		d.OutputTokens = usage[0].OutputTokens
		d.EstUSD = DailyEstUSD(usage[0].InputTokens, usage[0].OutputTokens)
	}

	// Flags for this puzzle.
	var flagged []string
	if err := s.DB.Model(&models.DailyAnswerFlag{}).Where("puzzle_id = ?", p.ID).
		Pluck("normalized_question", &flagged).Error; err != nil {
		return nil, err
	}
	isFlagged := make(map[string]bool, len(flagged))
	for _, f := range flagged {
		isFlagged[f] = true
	}

	// Every attempt for the day, newest first, with its user (if any).
	type attemptRow struct {
		Questions        []byte     `gorm:"column:questions"`
		Status           string     `gorm:"column:status"`
		Score            *int       `gorm:"column:score"`
		GuessCharacterID *uuid.UUID `gorm:"column:guess_character_id"`
		StartedAt        time.Time  `gorm:"column:started_at"`
		FinishedAt       *time.Time `gorm:"column:finished_at"`
		UserExists       bool       `gorm:"column:user_exists"`
		Username         string     `gorm:"column:username"`
		IsGuest          bool       `gorm:"column:is_guest"`
	}
	var rows []attemptRow
	err = s.DB.Raw(`
		SELECT da.questions AS questions, da.status AS status, da.score AS score,
		       da.guess_character_id AS guess_character_id,
		       da.started_at AS started_at, da.finished_at AS finished_at,
		       (u.id IS NOT NULL) AS user_exists,
		       COALESCE(u.username, '') AS username,
		       COALESCE(u.is_guest, false) AS is_guest
		FROM daily_attempts da
		LEFT JOIN users u ON u.id = da.user_id
		WHERE da.puzzle_id = ?
		ORDER BY da.started_at DESC, da.id DESC`, p.ID).Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	decoded := make([][]models.DailyQuestion, len(rows))
	for i := range rows {
		qs, err := decodeQuestions(&models.DailyAttempt{Questions: rows[i].Questions})
		if err != nil {
			return nil, err
		}
		decoded[i] = qs
	}

	var (
		scoreSum     int
		scoredWins   int // wins with a non-nil score, matching SQL AVG in List
		countedSum   int
		durations    []int
		wrongCounts  = map[uuid.UUID]int{}
		questionIdx  = map[string]int{}
		finishedRows int
	)
	d.TotalAttempts = len(rows)
	d.Started = len(rows)
	for i, r := range rows {
		qs := decoded[i]
		finished := r.Status == dailyStatusWon || r.Status == dailyStatusLost

		label, guest := r.Username, false
		switch {
		case !r.UserExists:
			label = "(deleted)"
		case r.IsGuest || r.Username == "":
			label, guest = "guest", true
		}
		if guest {
			d.Guests++
		} else if r.UserExists {
			d.SignedIn++
		}

		var dur *int
		if finished && r.FinishedAt != nil {
			sec := int(r.FinishedAt.Sub(r.StartedAt).Seconds())
			if sec < 0 {
				sec = 0
			}
			dur = &sec
		}

		if finished {
			finishedRows++
			counted, _ := countUsage(qs)
			countedSum += counted
			d.Distribution[distributionBucket(r.Status, r.Score)]++
			if dur != nil {
				durations = append(durations, *dur)
			}
			if r.Status == dailyStatusWon {
				d.Wins++
				if r.Score != nil {
					scoreSum += *r.Score
					scoredWins++
				}
			} else if r.GuessCharacterID != nil {
				wrongCounts[*r.GuessCharacterID]++
			}
		}

		if i < historyMaxAttempts {
			guessName := ""
			if r.GuessCharacterID != nil {
				guessName = names[*r.GuessCharacterID]
			}
			d.Attempts = append(d.Attempts, DayAttempt{
				UserLabel:   label,
				Guest:       guest,
				Status:      r.Status,
				Score:       r.Score,
				DurationSec: dur,
				Questions:   qs,
				GuessName:   guessName,
			})
		}
	}

	// Distinct questions: walk oldest first so the representative text is
	// the first one ever asked.
	for i := len(rows) - 1; i >= 0; i-- {
		for _, q := range decoded[i] {
			norm := NormalizeQuestion(q.Question)
			if idx, ok := questionIdx[norm]; ok {
				d.Questions[idx].Asked++
				continue
			}
			questionIdx[norm] = len(d.Questions)
			d.Questions = append(d.Questions, DayQuestion{
				Question:   q.Question,
				Normalized: norm,
				Verdict:    q.Verdict,
				Asked:      1,
				Flagged:    isFlagged[norm],
			})
		}
	}
	sort.SliceStable(d.Questions, func(i, j int) bool {
		if d.Questions[i].Asked != d.Questions[j].Asked {
			return d.Questions[i].Asked > d.Questions[j].Asked
		}
		return d.Questions[i].Question < d.Questions[j].Question
	})

	d.Finished = finishedRows
	d.WinPct = pct(d.Wins, d.Finished)
	if scoredWins > 0 {
		d.AvgScore = float64(scoreSum) / float64(scoredWins)
	}
	if d.Finished > 0 {
		d.AvgQuestions = float64(countedSum) / float64(d.Finished)
	}

	if len(durations) > 0 {
		sort.Ints(durations)
		n := len(durations)
		m := durations[n/2]
		if n%2 == 0 {
			m = (durations[n/2-1] + durations[n/2]) / 2
		}
		d.MedianSec = &m
	}

	var topID uuid.UUID
	topCount := 0
	for id, c := range wrongCounts {
		// Ties break on id so the result is stable.
		if c > topCount || (c == topCount && id.String() < topID.String()) {
			topID, topCount = id, c
		}
	}
	if topCount > 0 {
		name, ok := names[topID]
		if !ok {
			name = "(unknown)"
		}
		d.TopWrongGuess = &struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
		}{Name: name, Count: topCount}
	}

	return d, nil
}

// SetFlag flags (or unflags) the cached AI answer for a question on a day.
// The question may be original or normalized text. Both directions are
// idempotent. It returns the normalized question.
func (s *DailyHistoryService) SetFlag(date, question string, flagged bool) (string, error) {
	norm := NormalizeQuestion(question)
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return norm, errors.New("invalid date, expected YYYY-MM-DD")
	}
	var p models.DailyPuzzle
	if err := s.DB.Where("date = ?::date", date).First(&p).Error; err != nil {
		return norm, err
	}
	var answers []models.DailyAnswer
	err := s.DB.Where("puzzle_id = ? AND normalized_question = ?", p.ID, norm).Limit(1).Find(&answers).Error
	if err != nil {
		return norm, err
	}
	if len(answers) == 0 {
		return norm, ErrFlagNoAnswer
	}
	if answers[0].Verdict == models.VerdictInvalid {
		return norm, ErrFlagInvalid
	}
	if flagged {
		err = s.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.DailyAnswerFlag{
			PuzzleID:           p.ID,
			NormalizedQuestion: norm,
		}).Error
	} else {
		err = s.DB.Where("puzzle_id = ? AND normalized_question = ?", p.ID, norm).
			Delete(&models.DailyAnswerFlag{}).Error
	}
	if err != nil {
		return norm, err
	}
	return norm, nil
}

// SetStatsRow is one source set's aggregate over every daily it was used for.
type SetStatsRow struct {
	SetKey     string  `json:"setKey"`
	SetName    string  `json:"setName"`
	TimesUsed  int     `json:"timesUsed"`
	LastUsed   string  `json:"lastUsed"`
	Finished   int     `json:"finished"`
	WinPct     float64 `json:"winPct"` // percent, 0-100
	AvgScore   float64 `json:"avgScore"`
	UnclearPct float64 `json:"unclearPct"` // percent, 0-100, over daily_answers rows
}

// Sets returns per-set stats over puzzles dated today or earlier. Attempt and
// answer counts are aggregated per puzzle in SQL; the per-puzzle rows are then
// grouped in Go with historySet so the keys match List exactly.
func (s *DailyHistoryService) Sets() ([]SetStatsRow, error) {
	type row struct {
		Date        string     `gorm:"column:date"`
		SetName     string     `gorm:"column:set_name"`
		SourceSetID *uuid.UUID `gorm:"column:source_set_id"`
		SetExists   bool       `gorm:"column:set_exists"`
		Finished    int        `gorm:"column:finished"`
		Wins        int        `gorm:"column:wins"`
		ScoreSum    int64      `gorm:"column:score_sum"`
		ScoreN      int        `gorm:"column:score_n"`
		Answers     int        `gorm:"column:answers"`
		Unclear     int        `gorm:"column:unclear"`
	}
	var rows []row
	err := s.DB.Raw(`
		WITH p AS (
			SELECT id, date, set_name, source_set_id
			FROM daily_puzzles
			WHERE date <= ?::date
		), att AS (
			SELECT puzzle_id,
			       COUNT(*) FILTER (WHERE status IN (?, ?)) AS finished,
			       COUNT(*) FILTER (WHERE status = ?) AS wins,
			       CAST(COALESCE(SUM(score) FILTER (WHERE status = ?), 0) AS bigint) AS score_sum,
			       COUNT(score) FILTER (WHERE status = ?) AS score_n
			FROM daily_attempts
			WHERE puzzle_id IN (SELECT id FROM p)
			GROUP BY puzzle_id
		), ans AS (
			SELECT puzzle_id,
			       COUNT(*) AS answers,
			       COUNT(*) FILTER (WHERE verdict = ?) AS unclear
			FROM daily_answers
			WHERE puzzle_id IN (SELECT id FROM p)
			GROUP BY puzzle_id
		)
		SELECT TO_CHAR(p.date, 'YYYY-MM-DD') AS date,
		       p.set_name AS set_name,
		       p.source_set_id AS source_set_id,
		       (cs.id IS NOT NULL) AS set_exists,
		       COALESCE(a.finished, 0) AS finished,
		       COALESCE(a.wins, 0) AS wins,
		       COALESCE(a.score_sum, 0) AS score_sum,
		       COALESCE(a.score_n, 0) AS score_n,
		       COALESCE(n.answers, 0) AS answers,
		       COALESCE(n.unclear, 0) AS unclear
		FROM p
		LEFT JOIN att a ON a.puzzle_id = p.id
		LEFT JOIN ans n ON n.puzzle_id = p.id
		LEFT JOIN character_sets cs ON cs.id = p.source_set_id
		ORDER BY p.date DESC`,
		DailyDate(s.now()),
		dailyStatusWon, dailyStatusLost, dailyStatusWon, dailyStatusWon, dailyStatusWon,
		models.VerdictUnclear,
	).Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	type acc struct {
		row      SetStatsRow
		wins     int
		scoreSum int64
		scoreN   int
		answers  int
		unclear  int
	}
	groups := map[string]*acc{}
	var order []string
	for _, r := range rows { // newest first, so the first row sets LastUsed and the name
		name, key := historySet(r.SetName, r.SourceSetID, r.SetExists)
		g, ok := groups[key]
		if !ok {
			g = &acc{row: SetStatsRow{SetKey: key, SetName: name, LastUsed: normalizeDate(r.Date)}}
			groups[key] = g
			order = append(order, key)
		}
		g.row.TimesUsed++
		g.row.Finished += r.Finished
		g.wins += r.Wins
		g.scoreSum += r.ScoreSum
		g.scoreN += r.ScoreN
		g.answers += r.Answers
		g.unclear += r.Unclear
	}

	out := make([]SetStatsRow, 0, len(order))
	for _, key := range order {
		g := groups[key]
		g.row.WinPct = pct(g.wins, g.row.Finished)
		if g.scoreN > 0 {
			g.row.AvgScore = float64(g.scoreSum) / float64(g.scoreN)
		}
		g.row.UnclearPct = pct(g.unclear, g.answers)
		out = append(out, g.row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].TimesUsed != out[j].TimesUsed {
			return out[i].TimesUsed > out[j].TimesUsed
		}
		return out[i].LastUsed > out[j].LastUsed
	})
	return out, nil
}

// AITotals summarizes AI verdict quality over daily_answers rows (one per
// distinct question per day), unweighted.
type AITotals struct {
	Answers    int     `json:"answers"`
	Flagged    int     `json:"flagged"`
	Accuracy   float64 `json:"accuracy"`   // fraction, 0-1
	UnclearPct float64 `json:"unclearPct"` // percent, 0-100
	InvalidPct float64 `json:"invalidPct"` // percent, 0-100
}

// FlaggedAnswer is one flagged AI answer. Question is the normalized text.
type FlaggedAnswer struct {
	Date        string    `json:"date"`
	Number      int       `json:"number"`
	Question    string    `json:"question"`
	Verdict     string    `json:"verdict"`
	HiddenName  string    `json:"hiddenName"`
	HiddenImage string    `json:"hiddenImage"`
	FlaggedAt   time.Time `json:"flaggedAt"`
}

// AIReview returns AI totals over puzzles dated today or earlier, plus one
// page (50) of flagged answers, newest flag first.
func (s *DailyHistoryService) AIReview(page int) (AITotals, []FlaggedAnswer, bool, error) {
	if page < 1 {
		page = 1
	}
	today := DailyDate(s.now())

	var t struct {
		Answers int `gorm:"column:answers"`
		Invalid int `gorm:"column:invalid"`
		Unclear int `gorm:"column:unclear"`
		Flagged int `gorm:"column:flagged"`
	}
	err := s.DB.Raw(`
		SELECT COUNT(*) AS answers,
		       COUNT(*) FILTER (WHERE a.verdict = ?) AS invalid,
		       COUNT(*) FILTER (WHERE a.verdict = ?) AS unclear,
		       COUNT(f.puzzle_id) FILTER (WHERE a.verdict <> ?) AS flagged
		FROM daily_answers a
		JOIN daily_puzzles p ON p.id = a.puzzle_id
		LEFT JOIN daily_answer_flags f
		       ON f.puzzle_id = a.puzzle_id AND f.normalized_question = a.normalized_question
		WHERE p.date <= ?::date`,
		models.VerdictInvalid, models.VerdictUnclear, models.VerdictInvalid, today,
	).Scan(&t).Error
	if err != nil {
		return AITotals{}, nil, false, err
	}
	totals := AITotals{
		Answers:    t.Answers,
		Flagged:    t.Flagged,
		Accuracy:   1,
		UnclearPct: pct(t.Unclear, t.Answers),
		InvalidPct: pct(t.Invalid, t.Answers),
	}
	if denom := t.Answers - t.Invalid; denom > 0 {
		totals.Accuracy = 1 - float64(t.Flagged)/float64(denom)
	}

	type flagRow struct {
		Date        string    `gorm:"column:date"`
		Number      int       `gorm:"column:number"`
		Question    string    `gorm:"column:question"`
		Verdict     string    `gorm:"column:verdict"`
		HiddenName  string    `gorm:"column:hidden_name"`
		HiddenImage string    `gorm:"column:hidden_image"`
		FlaggedAt   time.Time `gorm:"column:flagged_at"`
	}
	var rows []flagRow
	err = s.DB.Raw(`
		SELECT TO_CHAR(p.date, 'YYYY-MM-DD') AS date,
		       p.number AS number,
		       f.normalized_question AS question,
		       a.verdict AS verdict,
		       COALESCE(c.name, '') AS hidden_name,
		       COALESCE(c.image, '') AS hidden_image,
		       f.created_at AS flagged_at
		FROM daily_answer_flags f
		JOIN daily_puzzles p ON p.id = f.puzzle_id
		JOIN daily_answers a
		  ON a.puzzle_id = f.puzzle_id AND a.normalized_question = f.normalized_question
		LEFT JOIN daily_puzzle_characters c ON c.id = p.hidden_character_id
		WHERE p.date <= ?::date
		ORDER BY f.created_at DESC, p.date DESC, f.normalized_question ASC
		LIMIT ? OFFSET ?`,
		today, aiReviewPageSize+1, (page-1)*aiReviewPageSize,
	).Scan(&rows).Error
	if err != nil {
		return AITotals{}, nil, false, err
	}
	hasMore := len(rows) > aiReviewPageSize
	if hasMore {
		rows = rows[:aiReviewPageSize]
	}
	list := make([]FlaggedAnswer, 0, len(rows))
	for _, r := range rows {
		list = append(list, FlaggedAnswer{
			Date:        normalizeDate(r.Date),
			Number:      r.Number,
			Question:    r.Question,
			Verdict:     r.Verdict,
			HiddenName:  r.HiddenName,
			HiddenImage: r.HiddenImage,
			FlaggedAt:   r.FlaggedAt,
		})
	}
	return totals, list, hasMore, nil
}
