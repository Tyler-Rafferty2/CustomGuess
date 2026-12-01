package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/tyler-rafferty2/GuessWho/internal/models"
	"gorm.io/gorm"
)

var (
	ErrIPBudget     = errors.New("daily AI per-IP limit reached")
	ErrGlobalBudget = errors.New("daily AI global limit reached")
)

// DailyBudget enforces per-IP and global daily caps on AI calls.
type DailyBudget struct {
	DB          *gorm.DB
	Redis       *redis.Client
	GlobalLimit int
	PerIPLimit  int
	Now         func() time.Time

	mu  sync.Mutex
	mem map[string]int // key: date|ip
}

func envInt(name string, def int) int {
	if v := os.Getenv(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func NewDailyBudget(db *gorm.DB, rdb *redis.Client) *DailyBudget {
	return &DailyBudget{
		DB:          db,
		Redis:       rdb,
		GlobalLimit: envInt("DAILY_AI_CALL_LIMIT", 5000),
		PerIPLimit:  envInt("DAILY_AI_PER_IP_LIMIT", 60),
		Now:         time.Now,
		mem:         map[string]int{},
	}
}

func (b *DailyBudget) today() string {
	now := time.Now
	if b.Now != nil {
		now = b.Now
	}
	return DailyDate(now())
}

// incrIP increments the per-IP counter and returns the new value.
func (b *DailyBudget) incrIP(ctx context.Context, date, ip string) int {
	if b.Redis != nil {
		key := fmt.Sprintf("daily:ai:ip:%s:%s", date, ip)
		n, err := b.Redis.Incr(ctx, key).Result()
		if err == nil {
			if n == 1 {
				b.Redis.Expire(ctx, key, 48*time.Hour)
			}
			return int(n)
		}
		// Redis error: fall through to the in-memory counter.
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.mem == nil {
		b.mem = map[string]int{}
	}
	prefix := date + "|"
	for k := range b.mem {
		if len(k) < len(prefix) || k[:len(prefix)] != prefix {
			delete(b.mem, k)
		}
	}
	b.mem[prefix+ip]++
	return b.mem[prefix+ip]
}

func (b *DailyBudget) decrIP(ctx context.Context, date, ip string) {
	if b.Redis != nil {
		key := fmt.Sprintf("daily:ai:ip:%s:%s", date, ip)
		if err := b.Redis.Decr(ctx, key).Err(); err == nil {
			return
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	k := date + "|" + ip
	if b.mem[k] > 0 {
		b.mem[k]--
	}
}

// Reserve claims one AI call for ip against the per-IP and global caps.
func (b *DailyBudget) Reserve(ctx context.Context, ip string) error {
	date := b.today()

	if b.incrIP(ctx, date, ip) > b.PerIPLimit {
		b.decrIP(ctx, date, ip)
		return ErrIPBudget
	}

	var calls int
	err := b.DB.Raw(`INSERT INTO daily_ai_usages (date, calls, input_tokens, output_tokens)
		VALUES (?::date, 1, 0, 0)
		ON CONFLICT (date) DO UPDATE SET calls = daily_ai_usages.calls + 1
		RETURNING calls`, date).Scan(&calls).Error
	if err != nil {
		b.decrIP(ctx, date, ip)
		return err
	}
	if calls > b.GlobalLimit {
		b.DB.Exec(`UPDATE daily_ai_usages SET calls = GREATEST(calls - 1, 0) WHERE date = ?::date`, date)
		b.decrIP(ctx, date, ip)
		return ErrGlobalBudget
	}
	return nil
}

// Release returns one reserved AI call for ip (today's per-IP and global
// counters), e.g. when the call failed before using any tokens. Counters never
// go below zero.
func (b *DailyBudget) Release(ctx context.Context, ip string) error {
	date := b.today()
	b.releaseIP(ctx, date, ip)
	return b.DB.Exec(`UPDATE daily_ai_usages SET calls = GREATEST(calls - 1, 0) WHERE date = ?::date`, date).Error
}

// releaseIP decrements the per-IP counter without letting it go negative.
func (b *DailyBudget) releaseIP(ctx context.Context, date, ip string) {
	if b.Redis != nil {
		key := fmt.Sprintf("daily:ai:ip:%s:%s", date, ip)
		n, err := b.Redis.Decr(ctx, key).Result()
		if err == nil {
			if n < 0 {
				b.Redis.Set(ctx, key, 0, 48*time.Hour)
			}
			return
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	k := date + "|" + ip
	if b.mem[k] > 0 {
		b.mem[k]--
	}
}

// RecordUsage adds token usage to the given date's row.
func (b *DailyBudget) RecordUsage(date string, u AIUsage) error {
	return b.DB.Exec(`INSERT INTO daily_ai_usages (date, calls, input_tokens, output_tokens)
		VALUES (?::date, 0, ?, ?)
		ON CONFLICT (date) DO UPDATE SET
			input_tokens = daily_ai_usages.input_tokens + EXCLUDED.input_tokens,
			output_tokens = daily_ai_usages.output_tokens + EXCLUDED.output_tokens`,
		date, u.InputTokens, u.OutputTokens).Error
}

// Today returns today's usage row (zero values if none yet).
func (b *DailyBudget) Today() (models.DailyAIUsage, error) {
	date := b.today()
	var rows []models.DailyAIUsage
	if err := b.DB.Where("date = ?::date", date).Limit(1).Find(&rows).Error; err != nil {
		return models.DailyAIUsage{}, err
	}
	if len(rows) == 0 {
		return models.DailyAIUsage{Date: date}, nil
	}
	rows[0].Date = normalizeDate(rows[0].Date)
	return rows[0], nil
}
