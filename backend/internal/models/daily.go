package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Verdicts returned by the AI judge for a daily-puzzle question.
const (
	VerdictYes     = "yes"
	VerdictNo      = "no"
	VerdictUnclear = "unclear"
	VerdictInvalid = "invalid"
)

// DailyPuzzle is one day's puzzle. Characters are snapshotted so the puzzle
// survives edits or deletion of the source set.
type DailyPuzzle struct {
	ID                uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	Date              string     `gorm:"type:date;uniqueIndex;not null" json:"date"` // YYYY-MM-DD
	Number            int        `json:"number"`
	SourceSetID       *uuid.UUID `gorm:"type:uuid" json:"source_set_id"`
	SetName           string     `json:"set_name"`
	CreatorUserID     *uuid.UUID `gorm:"type:uuid" json:"creator_user_id"`
	HiddenCharacterID uuid.UUID  `gorm:"type:uuid;not null" json:"hidden_character_id"`
	Source            string     `json:"source"` // "scheduled" | "auto"
	CreatedAt         time.Time  `json:"created_at"`

	Characters []DailyPuzzleCharacter `gorm:"foreignKey:PuzzleID;constraint:OnDelete:CASCADE" json:"characters"`
}

// BeforeCreate generates a UUID before inserting a new DailyPuzzle
func (p *DailyPuzzle) BeforeCreate(tx *gorm.DB) (err error) {
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	return
}

// DailyPuzzleCharacter is a snapshot of a character within a puzzle.
type DailyPuzzleCharacter struct {
	ID       uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	PuzzleID uuid.UUID `gorm:"type:uuid;not null;index" json:"puzzle_id"`
	Name     string    `gorm:"not null" json:"name"`
	Image    string    `json:"image"`
	Position int       `json:"position"`
}

// BeforeCreate generates a UUID before inserting a new DailyPuzzleCharacter
func (c *DailyPuzzleCharacter) BeforeCreate(tx *gorm.DB) (err error) {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	return
}

// DailyAnswer caches the AI verdict for a normalized question on a puzzle.
type DailyAnswer struct {
	PuzzleID           uuid.UUID `gorm:"type:uuid;primaryKey" json:"puzzle_id"`
	NormalizedQuestion string    `gorm:"primaryKey" json:"normalized_question"`
	Verdict            string    `gorm:"not null" json:"verdict"`
	CreatedAt          time.Time `json:"created_at"`
}

// DailyAnswerFlag marks a cached DailyAnswer as an incorrect AI verdict.
type DailyAnswerFlag struct {
	PuzzleID           uuid.UUID `gorm:"type:uuid;primaryKey" json:"puzzle_id"`
	NormalizedQuestion string    `gorm:"primaryKey" json:"normalized_question"`
	Note               string    `json:"note"`
	CreatedAt          time.Time `json:"created_at"`
}

// DailyQuestion is one entry in DailyAttempt.Questions (stored as JSON).
type DailyQuestion struct {
	Question string `json:"question"`
	Verdict  string `json:"verdict"`
	Counted  bool   `json:"counted"`
}

// DailyAttempt is one user's attempt at a puzzle. Questions holds a JSON
// array of DailyQuestion, marshaled/unmarshaled by the service.
type DailyAttempt struct {
	ID               uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	PuzzleID         uuid.UUID  `gorm:"type:uuid;not null;uniqueIndex:idx_daily_attempt_puzzle_user" json:"puzzle_id"`
	UserID           uuid.UUID  `gorm:"type:uuid;not null;uniqueIndex:idx_daily_attempt_puzzle_user;index" json:"user_id"`
	Questions        []byte     `gorm:"type:jsonb" json:"-"`
	Status           string     `gorm:"not null" json:"status"` // "in_progress" | "won" | "lost"
	GuessCharacterID *uuid.UUID `gorm:"type:uuid" json:"guess_character_id"`
	Score            *int       `json:"score"`
	StartedAt        time.Time  `json:"started_at"`
	FinishedAt       *time.Time `json:"finished_at"`
}

// BeforeCreate generates a UUID before inserting a new DailyAttempt
func (a *DailyAttempt) BeforeCreate(tx *gorm.DB) (err error) {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return
}

// DailyAIUsage tracks per-day AI spend for budget enforcement.
type DailyAIUsage struct {
	Date         string `gorm:"type:date;primaryKey" json:"date"`
	Calls        int    `json:"calls"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
}
