package handlers

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/tyler-rafferty2/GuessWho/internal/models"
	"github.com/tyler-rafferty2/GuessWho/internal/services"
	"gorm.io/gorm"
)

//go:embed admin.html
var adminHTML string

type AdminHandler struct {
	DB    *gorm.DB
	Cache services.SetCache
	Redis *redis.Client

	Players  *services.PlayerService
	Accounts *services.AccountDeletionService

	Daily  *services.DailyPuzzleService
	Budget *services.DailyBudget

	History *services.DailyHistoryService
}

func (h *AdminHandler) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// GET /admin-ui — serves the admin dashboard with the token pre-injected
func (h *AdminHandler) ServeUI(w http.ResponseWriter, r *http.Request) {
	token := os.Getenv("ADMIN_TOKEN")
	html := strings.Replace(adminHTML,
		`const ADMIN_TOKEN = ''`,
		fmt.Sprintf(`const ADMIN_TOKEN = '%s'`, token),
		1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(html))
}

// GET /admin/stats
func (h *AdminHandler) GetStats(w http.ResponseWriter, r *http.Request) {
	var registeredUsers, guestUsers, totalGames, gamesToday int64
	var activeLobbies, waitingLobbies, totalSets, publicSets, totalReports int64

	h.DB.Model(&models.User{}).Where("is_guest = false").Count(&registeredUsers)
	// Guests don't have a User row — count distinct guest sessions instead
	h.DB.Model(&models.Session{}).Where("is_guest = true").Distinct("user_id").Count(&guestUsers)
	h.DB.Model(&models.GameRecord{}).Count(&totalGames)

	today := time.Now().UTC().Truncate(24 * time.Hour)
	h.DB.Model(&models.GameRecord{}).Where("finished_at >= ?", today).Count(&gamesToday)

	h.DB.Model(&models.Lobby{}).Where("game_over = false AND game_started_at IS NOT NULL").Count(&activeLobbies)
	h.DB.Model(&models.Lobby{}).Where("game_over = false AND game_started_at IS NULL").Count(&waitingLobbies)

	h.DB.Model(&models.CharacterSet{}).Count(&totalSets)
	h.DB.Model(&models.CharacterSet{}).Where("public = true").Count(&publicSets)
	h.DB.Model(&models.SetReport{}).Count(&totalReports)

	stats := map[string]any{
		"total_users":           registeredUsers + guestUsers,
		"registered_users":      registeredUsers,
		"guest_users":           guestUsers,
		"total_games_played":    totalGames,
		"games_today":           gamesToday,
		"active_lobbies":        activeLobbies,
		"waiting_lobbies":       waitingLobbies,
		"total_character_sets":  totalSets,
		"public_character_sets": publicSets,
		"total_reports":         totalReports,
	}

	if h.Redis != nil {
		hits, misses, rate := services.CacheHitRate(h.Redis)
		stats["set_cache_hits"] = hits
		stats["set_cache_misses"] = misses
		stats["set_cache_hit_rate"] = rate
	}

	if daily, err := h.dailyOverview(); err != nil {
		log.Printf("admin stats: daily overview: %v", err)
	} else {
		stats["daily"] = daily
	}

	h.writeJSON(w, http.StatusOK, stats)
}

// dailyOverview summarizes the daily puzzle for the admin Overview: today's
// players and results, yesterday's players for comparison, all-time totals,
// and AI usage.
func (h *AdminHandler) dailyOverview() (map[string]any, error) {
	now := time.Now()
	today := services.DailyDate(now)
	yesterday := services.DailyDate(now.AddDate(0, 0, -1))

	type dayRow struct {
		Players  int64
		Finished int64
		Won      int64
		AvgScore *float64
	}
	dayStats := func(date string) (dayRow, error) {
		var row dayRow
		err := h.DB.Raw(`
			SELECT COUNT(*) AS players,
			       COUNT(*) FILTER (WHERE a.status <> 'in_progress') AS finished,
			       COUNT(*) FILTER (WHERE a.status = 'won') AS won,
			       AVG(a.score) FILTER (WHERE a.status = 'won') AS avg_score
			FROM daily_attempts a
			JOIN daily_puzzles p ON p.id = a.puzzle_id
			WHERE p.date = ?::date`, date).Scan(&row).Error
		return row, err
	}
	t, err := dayStats(today)
	if err != nil {
		return nil, err
	}
	y, err := dayStats(yesterday)
	if err != nil {
		return nil, err
	}

	var all struct {
		Attempts int64
		Players  int64
		Finished int64
		Won      int64
	}
	if err := h.DB.Raw(`
		SELECT COUNT(*) AS attempts,
		       COUNT(DISTINCT user_id) AS players,
		       COUNT(*) FILTER (WHERE status <> 'in_progress') AS finished,
		       COUNT(*) FILTER (WHERE status = 'won') AS won
		FROM daily_attempts`).Scan(&all).Error; err != nil {
		return nil, err
	}

	var ai struct {
		Calls        int64
		InputTokens  int64
		OutputTokens int64
	}
	if err := h.DB.Model(&models.DailyAIUsage{}).
		Select("COALESCE(SUM(calls), 0) AS calls, COALESCE(SUM(input_tokens), 0) AS input_tokens, COALESCE(SUM(output_tokens), 0) AS output_tokens").
		Scan(&ai).Error; err != nil {
		return nil, err
	}
	u, err := h.Budget.Today()
	if err != nil {
		return nil, err
	}

	winRate := func(won, finished int64) float64 {
		if finished == 0 {
			return 0
		}
		return float64(won) / float64(finished) * 100
	}

	return map[string]any{
		"today_players":     t.Players,
		"today_finished":    t.Finished,
		"today_won":         t.Won,
		"today_win_rate":    winRate(t.Won, t.Finished),
		"today_avg_score":   t.AvgScore,
		"yesterday_players": y.Players,
		"total_attempts":    all.Attempts,
		"unique_players":    all.Players,
		"total_win_rate":    winRate(all.Won, all.Finished),
		"today_ai_calls":    u.Calls,
		"ai_call_limit":     h.Budget.GlobalLimit,
		"today_ai_est_usd":  services.DailyEstUSD(u.InputTokens, u.OutputTokens),
		"total_ai_calls":    ai.Calls,
		"total_ai_est_usd":  services.DailyEstUSD(ai.InputTokens, ai.OutputTokens),
	}, nil
}

// GET /admin/users?page=1&limit=50
func (h *AdminHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 || limit > 200 {
		limit = 50
	}
	offset := (page - 1) * limit

	type adminUserRow struct {
		ID         string     `json:"id"`
		Email      string     `json:"email"`
		Username   string     `json:"username"`
		IsGuest    bool       `json:"is_guest"`
		CreatedAt  time.Time  `json:"created_at"`
		GameCount  int64      `json:"game_count"`
		LastLogin  *time.Time `json:"last_login"`
		LastPlayed *time.Time `json:"last_played"`
	}

	filter := r.URL.Query().Get("filter")

	query := h.DB.Table("users").
		Select(`users.id, users.email, users.username, users.is_guest, users.created_at,
			COUNT(DISTINCT game_records.id) AS game_count,
			MAX(sessions.created_at) AS last_login,
			MAX(game_records.finished_at) AS last_played`).
		Joins("LEFT JOIN game_records ON game_records.user_id = users.id").
		Joins("LEFT JOIN sessions ON sessions.user_id = users.id").
		Group("users.id").
		Order("users.created_at DESC")

	countQuery := h.DB.Model(&models.User{})
	switch filter {
	case "registered":
		query = query.Where("users.is_guest = false")
		countQuery = countQuery.Where("is_guest = false")
	case "guest":
		query = query.Where("users.is_guest = true")
		countQuery = countQuery.Where("is_guest = true")
	}

	if q := strings.TrimSpace(r.URL.Query().Get("q")); len(q) >= 2 {
		pattern := "%" + services.EscapeLike(q) + "%"
		query = query.Where("users.username ILIKE ? OR users.email ILIKE ?", pattern, pattern)
		countQuery = countQuery.Where("users.username ILIKE ? OR users.email ILIKE ?", pattern, pattern)
	}

	var results []adminUserRow
	query.Limit(limit).Offset(offset).Scan(&results)

	var total int64
	countQuery.Count(&total)

	h.writeJSON(w, http.StatusOK, map[string]any{
		"total": total,
		"page":  page,
		"limit": limit,
		"users": results,
	})
}

// DELETE /admin/users/{id}
func (h *AdminHandler) DeleteUser(w http.ResponseWriter, r *http.Request) {
	uid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	if err := h.Accounts.Delete(uid); err != nil {
		if errors.Is(err, services.ErrUserNotFound) {
			http.Error(w, "user not found", http.StatusNotFound)
			return
		}
		log.Printf("admin delete user %s: %v", uid, err)
		http.Error(w, "delete failed", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// GET /admin/users/{id}/deletion-preview
func (h *AdminHandler) DeletionPreview(w http.ResponseWriter, r *http.Request) {
	uid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	preview, err := h.Accounts.Preview(uid)
	if err != nil {
		if errors.Is(err, services.ErrUserNotFound) {
			http.Error(w, "user not found", http.StatusNotFound)
			return
		}
		log.Printf("admin deletion preview %s: %v", uid, err)
		http.Error(w, "preview failed", http.StatusInternalServerError)
		return
	}
	h.writeJSON(w, http.StatusOK, preview)
}

// GET /admin/lobbies?active=true
func (h *AdminHandler) ListLobbies(w http.ResponseWriter, r *http.Request) {
	type adminLobbyRow struct {
		ID               string     `json:"id"`
		Code             string     `json:"code"`
		HostUsername     string     `json:"host_username"`
		PlayerNames      []string   `json:"player_names"`
		GameOver         bool       `json:"game_over"`
		GameStartedAt    *time.Time `json:"game_started_at"`
		CreatedAt        time.Time  `json:"created_at"`
		LastActive       time.Time  `json:"last_active"`
		CharacterSetName string     `json:"character_set_name"`
	}

	var lobbies []models.Lobby
	query := h.DB.
		Preload("Players").
		Preload("User").
		Preload("CharacterSet").
		Order("last_active DESC").
		Limit(100)

	if r.URL.Query().Get("active") == "true" {
		query = query.Where("game_over = false")
	}
	query.Find(&lobbies)

	rows := make([]adminLobbyRow, 0, len(lobbies))
	for _, l := range lobbies {
		names := make([]string, 0, len(l.Players))
		for _, p := range l.Players {
			names = append(names, p.Name)
		}
		rows = append(rows, adminLobbyRow{
			ID:               l.ID.String(),
			Code:             l.Code,
			HostUsername:     l.User.Username,
			PlayerNames:      names,
			GameOver:         l.GameOver,
			GameStartedAt:    l.GameStartedAt,
			CreatedAt:        l.CreatedAt,
			LastActive:       l.LastActive,
			CharacterSetName: l.CharacterSet.Name,
		})
	}

	h.writeJSON(w, http.StatusOK, map[string]any{"lobbies": rows})
}

// DELETE /admin/lobbies/{id}
func (h *AdminHandler) DeleteLobby(w http.ResponseWriter, r *http.Request) {
	uid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	h.DB.Delete(&models.Lobby{}, uid)
	w.WriteHeader(http.StatusNoContent)
}

// GET /admin/reports
func (h *AdminHandler) ListReports(w http.ResponseWriter, r *http.Request) {
	type reportEntry struct {
		Reason    string    `json:"reason"`
		CreatedAt time.Time `json:"created_at"`
	}
	type reportedSet struct {
		ID              string        `json:"id"`
		Name            string        `json:"name"`
		CreatorUsername string        `json:"creator_username"`
		ReportCount     int           `json:"report_count"`
		Public          bool          `json:"public"`
		Hidden          bool          `json:"hidden"`
		Reports         []reportEntry `json:"reports"`
	}

	var sets []models.CharacterSet
	h.DB.Where("report_count > 0").Order("report_count DESC").Find(&sets)

	if len(sets) == 0 {
		h.writeJSON(w, http.StatusOK, map[string]any{"reported_sets": []any{}})
		return
	}

	setIDs := make([]uuid.UUID, len(sets))
	userIDs := make([]uuid.UUID, len(sets))
	for i, s := range sets {
		setIDs[i] = s.ID
		userIDs[i] = s.UserID
	}

	var creators []models.User
	h.DB.Where("id IN ?", userIDs).Find(&creators)
	creatorMap := make(map[uuid.UUID]string, len(creators))
	for _, u := range creators {
		creatorMap[u.ID] = u.Username
	}

	var reports []models.SetReport
	h.DB.Where("set_id IN ?", setIDs).Find(&reports)
	reportsBySet := make(map[uuid.UUID][]reportEntry)
	for _, rp := range reports {
		reportsBySet[rp.SetID] = append(reportsBySet[rp.SetID], reportEntry{
			Reason:    string(rp.Reason),
			CreatedAt: rp.CreatedAt,
		})
	}

	result := make([]reportedSet, 0, len(sets))
	for _, s := range sets {
		entries := reportsBySet[s.ID]
		if entries == nil {
			entries = []reportEntry{}
		}
		result = append(result, reportedSet{
			ID:              s.ID.String(),
			Name:            s.Name,
			CreatorUsername: creatorMap[s.UserID],
			ReportCount:     s.ReportCount,
			Public:          s.Public,
			Hidden:          s.ReportCount >= services.ReportThreshold,
			Reports:         entries,
		})
	}

	h.writeJSON(w, http.StatusOK, map[string]any{"reported_sets": result})
}

// DELETE /admin/sets/{id}
func (h *AdminHandler) DeleteSet(w http.ResponseWriter, r *http.Request) {
	uid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	if err := h.Players.AdminDeleteSet(uid); err != nil {
		h.setError(w, "delete set", uid, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *AdminHandler) setError(w http.ResponseWriter, op string, id uuid.UUID, err error) {
	if errors.Is(err, services.ErrSetNotFound) {
		http.Error(w, "set not found", http.StatusNotFound)
		return
	}
	log.Printf("admin %s %s: %v", op, id, err)
	http.Error(w, "operation failed", http.StatusInternalServerError)
}

// GET /admin/sets/{id}
func (h *AdminHandler) GetSet(w http.ResponseWriter, r *http.Request) {
	uid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	set, err := h.Players.AdminGetSet(uid)
	if err != nil {
		h.setError(w, "get set", uid, err)
		return
	}
	type characterRow struct {
		Name  string `json:"name"`
		Image string `json:"image"`
	}
	chars := make([]characterRow, 0, len(set.Characters))
	for _, c := range set.Characters {
		chars = append(chars, characterRow{Name: c.Name, Image: c.Image})
	}
	h.writeJSON(w, http.StatusOK, map[string]any{
		"id":           set.ID.String(),
		"name":         set.Name,
		"public":       set.Public,
		"report_count": set.ReportCount,
		"cover_image":  set.CoverImage,
		"characters":   chars,
	})
}

// POST /admin/sets/{id}/make-private
func (h *AdminHandler) MakeSetPrivate(w http.ResponseWriter, r *http.Request) {
	uid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	if err := h.Players.AdminMakePrivate(uid); err != nil {
		h.setError(w, "make private", uid, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /admin/users/{id}/sets
func (h *AdminHandler) GetUserSets(w http.ResponseWriter, r *http.Request) {
	uid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	type characterRow struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Image string `json:"image"`
	}
	type setRow struct {
		ID          string         `json:"id"`
		Name        string         `json:"name"`
		Description string         `json:"description"`
		CoverImage  string         `json:"cover_image"`
		Public      bool           `json:"public"`
		PlayCount   int            `json:"play_count"`
		ReportCount int            `json:"report_count"`
		CreatedAt   time.Time      `json:"created_at"`
		Characters  []characterRow `json:"characters"`
	}

	var sets []models.CharacterSet
	h.DB.Where("user_id = ?", uid).Preload("Characters").Order("created_at DESC").Find(&sets)

	result := make([]setRow, 0, len(sets))
	for _, s := range sets {
		chars := make([]characterRow, 0, len(s.Characters))
		for _, c := range s.Characters {
			chars = append(chars, characterRow{ID: c.ID.String(), Name: c.Name, Image: c.Image})
		}
		result = append(result, setRow{
			ID:          s.ID.String(),
			Name:        s.Name,
			Description: s.Description,
			CoverImage:  s.CoverImage,
			Public:      s.Public,
			PlayCount:   s.PlayCount,
			ReportCount: s.ReportCount,
			CreatedAt:   s.CreatedAt,
			Characters:  chars,
		})
	}

	h.writeJSON(w, http.StatusOK, map[string]any{"sets": result})
}

// POST /admin/sets/{id}/clear-reports
func (h *AdminHandler) ClearReports(w http.ResponseWriter, r *http.Request) {
	uid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	h.DB.Where("set_id = ?", uid).Delete(&models.SetReport{})
	h.DB.Model(&models.CharacterSet{}).Where("id = ?", uid).Update("report_count", 0)
	if h.Cache != nil {
		h.Cache.InvalidateSet(uid)
	}
	h.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// GET /admin/poll — vote counts and comments for the current homepage poll
func (h *AdminHandler) GetPollResults(w http.ResponseWriter, r *http.Request) {
	poll := services.CurrentPoll

	var counts []struct {
		OptionKey string
		Count     int64
	}
	if err := h.DB.Model(&models.PollVote{}).
		Select("option_key, COUNT(*) AS count").
		Where("poll_id = ?", poll.ID).
		Group("option_key").
		Scan(&counts).Error; err != nil {
		h.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to load counts"})
		return
	}
	byKey := map[string]int64{}
	for _, c := range counts {
		byKey[c.OptionKey] = c.Count
	}

	type optionRow struct {
		Key   string `json:"key"`
		Label string `json:"label"`
		Count int64  `json:"count"`
	}
	options := make([]optionRow, 0, len(poll.Options))
	var total int64
	for _, o := range poll.Options {
		options = append(options, optionRow{Key: o.Key, Label: o.Label, Count: byKey[o.Key]})
		total += byKey[o.Key]
	}

	type commentRow struct {
		OptionKey string    `json:"optionKey"`
		Comment   string    `json:"comment"`
		Username  string    `json:"username"`
		UpdatedAt time.Time `json:"updatedAt"`
	}
	comments := []commentRow{}
	if err := h.DB.Table("poll_votes").
		Select("poll_votes.option_key, poll_votes.comment, users.username, poll_votes.updated_at").
		Joins("LEFT JOIN users ON users.id = poll_votes.user_id").
		Where("poll_votes.poll_id = ? AND poll_votes.comment <> ''", poll.ID).
		Order("poll_votes.updated_at DESC").
		Scan(&comments).Error; err != nil {
		h.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to load comments"})
		return
	}

	h.writeJSON(w, http.StatusOK, map[string]any{
		"pollId":   poll.ID,
		"question": poll.Question,
		"total":    total,
		"options":  options,
		"comments": comments,
	})
}

// ---- Daily puzzle scheduling ----

type adminDailyChar struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Image string `json:"image"`
}

type adminDailyPuzzle struct {
	Source      string           `json:"source"`
	SetName     string           `json:"setName"`
	SourceSetID *string          `json:"sourceSetId"`
	Board       []adminDailyChar `json:"board"`
	HiddenID    string           `json:"hiddenId"`
}

type adminDailyDay struct {
	Date   string            `json:"date"`
	Number int               `json:"number"`
	Puzzle *adminDailyPuzzle `json:"puzzle"`
}

func toAdminDailyPuzzle(p *models.DailyPuzzle) *adminDailyPuzzle {
	out := &adminDailyPuzzle{
		Source:   p.Source,
		SetName:  p.SetName,
		HiddenID: p.HiddenCharacterID.String(),
		Board:    make([]adminDailyChar, 0, len(p.Characters)),
	}
	if p.SourceSetID != nil {
		id := p.SourceSetID.String()
		out.SourceSetID = &id
	}
	for _, c := range p.Characters {
		out.Board = append(out.Board, adminDailyChar{ID: c.ID.String(), Name: c.Name, Image: c.Image})
	}
	return out
}

// dailyAdminError maps service errors to HTTP responses.
func (h *AdminHandler) dailyAdminError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, services.ErrPastDate),
		errors.Is(err, services.ErrSetNotSchedulable),
		errors.Is(err, services.ErrSetTooSmall),
		errors.Is(err, services.ErrSourceSetGone),
		errors.Is(err, services.ErrBeforeLaunch),
		errors.Is(err, services.ErrBadPick):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, gorm.ErrRecordNotFound):
		http.Error(w, "no puzzle for that date", http.StatusNotFound)
	default:
		log.Printf("admin daily: %v", err)
		http.Error(w, "daily puzzle operation failed", http.StatusInternalServerError)
	}
}

func adminDailyDateParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	date := chi.URLParam(r, "date")
	if _, err := time.Parse("2006-01-02", date); err != nil {
		http.Error(w, "invalid date, expected YYYY-MM-DD", http.StatusBadRequest)
		return "", false
	}
	return date, true
}

// GET /admin/daily
func (h *AdminHandler) GetDaily(w http.ResponseWriter, r *http.Request) {
	const days = 14
	puzzles, err := h.Daily.Upcoming(days)
	if err != nil {
		h.dailyAdminError(w, err)
		return
	}
	byDate := make(map[string]*models.DailyPuzzle, len(puzzles))
	for i := range puzzles {
		byDate[puzzles[i].Date] = &puzzles[i]
	}

	start, err := time.Parse("2006-01-02", services.DailyDate(time.Now()))
	if err != nil {
		h.dailyAdminError(w, err)
		return
	}
	list := make([]adminDailyDay, 0, days)
	for i := 0; i < days; i++ {
		date := start.AddDate(0, 0, i).Format("2006-01-02")
		day := adminDailyDay{Date: date, Number: services.PuzzleNumber(date)}
		if p, ok := byDate[date]; ok {
			day.Puzzle = toAdminDailyPuzzle(p)
		}
		list = append(list, day)
	}

	u, err := h.Budget.Today()
	if err != nil {
		h.dailyAdminError(w, err)
		return
	}
	todayAttempts, err := h.Daily.TodayAttemptCount()
	if err != nil {
		h.dailyAdminError(w, err)
		return
	}
	estUsd := services.DailyEstUSD(u.InputTokens, u.OutputTokens)
	h.writeJSON(w, http.StatusOK, map[string]any{
		"days":          list,
		"todayAttempts": todayAttempts,
		"usage": map[string]any{
			"calls":        u.Calls,
			"limit":        h.Budget.GlobalLimit,
			"inputTokens":  u.InputTokens,
			"outputTokens": u.OutputTokens,
			"estUsd":       estUsd,
		},
	})
}

// adminDailyPickBody is the optional face pick in schedule/replace bodies.
type adminDailyPickBody struct {
	CharacterIDs []string `json:"characterIds"`
	HiddenID     string   `json:"hiddenId"`
}

// toBoardPick parses the pick; nil when nothing was picked.
func (b adminDailyPickBody) toBoardPick() (*services.BoardPick, error) {
	hidden := strings.TrimSpace(b.HiddenID)
	if len(b.CharacterIDs) == 0 && hidden == "" {
		return nil, nil
	}
	pick := &services.BoardPick{CharacterIDs: make([]uuid.UUID, 0, len(b.CharacterIDs))}
	for _, raw := range b.CharacterIDs {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			return nil, errors.New("invalid character id")
		}
		pick.CharacterIDs = append(pick.CharacterIDs, id)
	}
	if hidden != "" {
		id, err := uuid.Parse(hidden)
		if err != nil {
			return nil, errors.New("invalid hidden id")
		}
		pick.HiddenID = &id
	}
	return pick, nil
}

// PUT /admin/daily/{date}  {setId, characterIds?, hiddenId?}
func (h *AdminHandler) ScheduleDaily(w http.ResponseWriter, r *http.Request) {
	date, ok := adminDailyDateParam(w, r)
	if !ok {
		return
	}
	var body struct {
		SetID string `json:"setId"`
		adminDailyPickBody
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	setID, err := uuid.Parse(strings.TrimSpace(body.SetID))
	if err != nil {
		http.Error(w, "invalid set id", http.StatusBadRequest)
		return
	}
	pick, err := body.toBoardPick()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	p, err := h.Daily.SchedulePicked(date, setID, pick)
	if err != nil {
		h.dailyAdminError(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, adminDailyDay{Date: p.Date, Number: p.Number, Puzzle: toAdminDailyPuzzle(p)})
}

// DELETE /admin/daily/{date}
func (h *AdminHandler) ClearDaily(w http.ResponseWriter, r *http.Request) {
	date, ok := adminDailyDateParam(w, r)
	if !ok {
		return
	}
	if err := h.Daily.Clear(date); err != nil {
		h.dailyAdminError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /admin/daily/{date}/reroll
func (h *AdminHandler) RerollDaily(w http.ResponseWriter, r *http.Request) {
	date, ok := adminDailyDateParam(w, r)
	if !ok {
		return
	}
	p, err := h.Daily.Reroll(date)
	if err != nil {
		h.dailyAdminError(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, adminDailyDay{Date: p.Date, Number: p.Number, Puzzle: toAdminDailyPuzzle(p)})
}

// POST /admin/daily/today/replace  {setId?, characterIds?, hiddenId?}
// An empty or missing setId re-rolls today (fully random) from its current
// source set. Today's attempts, answers and flags are cleared.
func (h *AdminHandler) ReplaceTodayDaily(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SetID string `json:"setId"`
		adminDailyPickBody
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	var setID *uuid.UUID
	if raw := strings.TrimSpace(body.SetID); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			http.Error(w, "invalid set id", http.StatusBadRequest)
			return
		}
		setID = &id
	}
	pick, err := body.toBoardPick()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	p, err := h.Daily.ReplaceTodayPicked(setID, pick)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			http.Error(w, "no puzzle for today yet", http.StatusNotFound)
			return
		}
		h.dailyAdminError(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, adminDailyDay{Date: p.Date, Number: p.Number, Puzzle: toAdminDailyPuzzle(p)})
}

// GET /admin/sets/{id}/daily-characters
// The set's daily-eligible characters (R2 images) for the face picker. Works
// for any set so the admin can preview; scheduling still enforces the rules.
func (h *AdminHandler) GetSetDailyCharacters(w http.ResponseWriter, r *http.Request) {
	setID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	set, chars, err := h.Daily.SetDailyCharacters(setID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			http.Error(w, "set not found", http.StatusNotFound)
			return
		}
		log.Printf("admin daily characters %s: %v", setID, err)
		http.Error(w, "failed to load set", http.StatusInternalServerError)
		return
	}
	sort.Slice(chars, func(i, j int) bool { return chars[i].Name < chars[j].Name })
	out := make([]adminDailyChar, 0, len(chars))
	for _, c := range chars {
		out = append(out, adminDailyChar{ID: c.ID.String(), Name: c.Name, Image: c.Image})
	}
	h.writeJSON(w, http.StatusOK, map[string]any{
		"id":          set.ID.String(),
		"name":        set.Name,
		"public":      set.Public,
		"reportCount": set.ReportCount,
		"characters":  out,
	})
}

func historyPage(r *http.Request) int {
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 1 {
		return 1
	}
	if page > 1_000_000 {
		return 1_000_000
	}
	return page
}

func (h *AdminHandler) historyError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, services.ErrHistoryFuture):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, services.ErrFlagInvalid):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, services.ErrFlagNoAnswer):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, gorm.ErrRecordNotFound):
		http.Error(w, "not found", http.StatusNotFound)
	default:
		log.Printf("admin daily history: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

// GET /admin/daily/history?page=N
func (h *AdminHandler) ListDailyHistory(w http.ResponseWriter, r *http.Request) {
	rows, hasMore, err := h.History.List(historyPage(r))
	if err != nil {
		h.historyError(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "hasMore": hasMore})
}

// GET /admin/daily/history/sets
func (h *AdminHandler) DailyHistorySets(w http.ResponseWriter, r *http.Request) {
	sets, err := h.History.Sets()
	if err != nil {
		h.historyError(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"sets": sets})
}

// GET /admin/daily/history/ai?page=N
func (h *AdminHandler) DailyHistoryAI(w http.ResponseWriter, r *http.Request) {
	totals, flagged, hasMore, err := h.History.AIReview(historyPage(r))
	if err != nil {
		h.historyError(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"totals": totals, "flagged": flagged, "hasMore": hasMore})
}

// GET /admin/daily/history/{date}
func (h *AdminHandler) GetDailyHistoryDay(w http.ResponseWriter, r *http.Request) {
	date, ok := adminDailyDateParam(w, r)
	if !ok {
		return
	}
	detail, err := h.History.Day(date)
	if err != nil {
		h.historyError(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, detail)
}

func (h *AdminHandler) setDailyFlag(w http.ResponseWriter, r *http.Request, flagged bool) {
	date, ok := adminDailyDateParam(w, r)
	if !ok {
		return
	}
	var body struct {
		Question string `json:"question"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	norm, err := h.History.SetFlag(date, body.Question, flagged)
	if err != nil {
		h.historyError(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"normalized": norm, "flagged": flagged})
}

// POST /admin/daily/history/{date}/flags
func (h *AdminHandler) FlagDailyAnswer(w http.ResponseWriter, r *http.Request) {
	h.setDailyFlag(w, r, true)
}

// DELETE /admin/daily/history/{date}/flags
func (h *AdminHandler) UnflagDailyAnswer(w http.ResponseWriter, r *http.Request) {
	h.setDailyFlag(w, r, false)
}
