package routes

import (
	"net/http"
	"os"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/tyler-rafferty2/GuessWho/internal/config"
	"github.com/tyler-rafferty2/GuessWho/internal/handlers"
	"github.com/tyler-rafferty2/GuessWho/internal/middleware"
	"github.com/tyler-rafferty2/GuessWho/internal/services"
)

func MountRoutes(r chi.Router) {

	// Create chat hub and start it
	chatHub := services.NewHub()
	go chatHub.Run()

	// Create services
	emailService := services.NewEmailService(os.Getenv("RESEND_API_KEY"), os.Getenv("RESEND_FROM_EMAIL"))
	appBaseURL := os.Getenv("APP_BASE_URL")
	if appBaseURL == "" {
		appBaseURL = "http://localhost:3080"
	}
	sessionService := services.NewSessionService(config.DB)
	userService := services.NewUserService(config.DB, emailService, appBaseURL)
	lobbyService := services.NewLobbyService(config.DB, chatHub)
	chatHub.DisconnectHandler = lobbyService.ForfeitByPlayerID
	chatHub.PreGameDisconnectHandler = lobbyService.PreGameForfeitByPlayerID
	chatHub.IsGameStarted = lobbyService.IsGameStarted
	chatHub.TurnExpiredHandler = lobbyService.ForfeitByPlayerID

	wsHandler := handlers.NewWebSocketHandler(chatHub, lobbyService)
	var setCache services.SetCache
	if config.Redis != nil {
		setCache = services.NewRedisSetCache(config.Redis)
	}
	imageCleaner := &services.ImageCleaner{DB: config.DB, Store: config.R2Store{}, Async: true}
	playerService := services.NewPlayerService(config.DB, setCache, imageCleaner)
	gameStateService := services.NewGameStateService(config.DB)
	pollService := services.NewPollService(config.DB)
	friendService := services.NewFriendService(config.DB)
	followService := services.NewFollowService(config.DB, playerService)
	profileService := &services.ProfileService{DB: config.DB, Friends: friendService, Follows: followService, Players: playerService}
	presenceHub := services.NewPresenceHub(friendService)
	lobbyService.Presence = presenceHub
	friendService.Notify = func(userIDs ...uuid.UUID) {
		for _, id := range userIDs {
			presenceHub.SendToUser(id, services.PresenceEvent{Type: "friends_changed", Data: struct{}{}})
		}
	}

	// Create handler structs
	userHandler := &handlers.UserHandler{Service: userService, SessionService: sessionService}
	contactHandler := &handlers.ContactHandler{EmailService: emailService}
	authHandler := handlers.NewAuthHandler(sessionService)
	lobbyHandler := &handlers.LobbyHandler{Service: lobbyService}
	playerHandler := &handlers.PlayerHandler{Service: playerService}
	gameStateHandler := &handlers.GameStateHandler{Service: gameStateService}
	pollHandler := &handlers.PollHandler{Service: pollService}
	inviteService := services.NewInviteService(services.NewLobbyInvites(lobbyService), presenceHub, friendService, services.InviteTTL)
	socialHandler := &handlers.SocialHandler{Follows: followService, Friends: friendService, Profiles: profileService, Presence: presenceHub, Invites: inviteService}
	presenceWSHandler := handlers.NewPresenceWSHandler(presenceHub, sessionService)

	userMiddleware := middleware.NewUserMiddleware(sessionService)

	r.Use(middleware.CORSMiddleware)
	r.Use(middleware.RateLimitMiddleware)

	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("Hello from API"))
	})

	// Auth routes
	r.Route("/auth", func(r chi.Router) {
		r.Post("/session", authHandler.GetOrCreateSession)
		r.Post("/logout", authHandler.Logout)

		r.Group(func(r chi.Router) {
			r.Use(userMiddleware)
			r.Get("/me", authHandler.GetMe)
		})
	})

	r.Route("/users", func(r chi.Router) {
		r.Post("/signup", userHandler.SignUpHandler)
		r.Post("/signin", userHandler.SignInHandler)
		r.Get("/{id}", userHandler.GetUserHandler)
		r.Post("/forgot-password", userHandler.ForgotPasswordHandler)
		r.Post("/reset-password", userHandler.ResetPasswordHandler)

		r.Group(func(r chi.Router) {
			r.Use(userMiddleware)
			r.Put("/username", userHandler.UpdateUsernameHandler)
			r.With(middleware.StrictRateLimitMiddleware).Get("/search", socialHandler.SearchUsersHandler)
		})
	})

	r.Route("/lobby", func(r chi.Router) {
		r.Get("/{lobbyId}/status", lobbyHandler.GetLobbyStatus)
		r.Get("/{lobbyID}/messages", lobbyHandler.GetMessageHistoryHandler)

		r.Group(func(r chi.Router) {
			r.Use(userMiddleware)

			r.Post("/create", lobbyHandler.CreateLobbyHandler)
			r.Get("/active", lobbyHandler.GetActiveLobbyHandler)
			r.Get("/find", lobbyHandler.FindLobbyHandler)
			r.Post("/join", lobbyHandler.JoinLobbyHandler)
			r.Get("/{lobbyID}", lobbyHandler.GetLobbyHandler)
			r.Post("/{lobbyID}/rematch", lobbyHandler.RequestRematchHandler)
			r.Post("/{lobbyID}/rematch/accept", lobbyHandler.AcceptRematchHandler)
			r.Post("/{lobbyID}/rematch/decline", lobbyHandler.DeclineRematchHandler)
			r.Post("/{lobbyID}/feedback", lobbyHandler.SubmitFeedbackHandler)

			r.With(middleware.StrictRateLimitMiddleware).Post("/move", lobbyHandler.MakeMoveHandler)
			r.With(middleware.StrictRateLimitMiddleware).Post("/guess", lobbyHandler.GuessLobbyHandler)
			r.With(middleware.StrictRateLimitMiddleware).Post("/setSecretChar", lobbyHandler.SetSecretCharHandler)
			r.With(middleware.StrictRateLimitMiddleware).Post("/forfeit", lobbyHandler.ForfeitHandler)
			r.With(middleware.StrictRateLimitMiddleware).Post("/ready", lobbyHandler.ReadyHandler)
			r.With(middleware.StrictRateLimitMiddleware).Post("/unready", lobbyHandler.UnreadyHandler)
		})
	})

	r.Route("/gameState", func(r chi.Router) {
		r.Use(userMiddleware)
		r.Get("/{lobbyID}", gameStateHandler.GetGameStateHandler)
	})

	optionalUserMiddleware := middleware.NewOptionalUserMiddleware(sessionService)

	r.Route("/player", func(r chi.Router) {
		r.With(optionalUserMiddleware).Get("/set/public", playerHandler.GetSetFromPublicHandler)
		r.With(optionalUserMiddleware).Get("/set/public/{setId}", playerHandler.GetPublicSetByIDHandler)
		r.With(optionalUserMiddleware).Post("/set/{setId}/report", playerHandler.ReportSetHandler)

		r.Group(func(r chi.Router) {
			r.Use(userMiddleware)

			r.Get("/", playerHandler.GetPlayersHandler)
			r.Get("/stats", playerHandler.GetStatsHandler)
			r.Post("/set/create", playerHandler.CreateSetHandler)
			r.Get("/set/player", playerHandler.GetSetFromPlayerHandler)
			r.Get("/set/{setId}", playerHandler.GetSetByIDHandler)
			r.Put("/set/{setId}", playerHandler.UpdateSetHandler)
			r.Delete("/set/{setId}", playerHandler.DeleteSetHandler)
			r.Post("/set/{setId}/like", playerHandler.ToggleLikeHandler)
		})
	})

	r.Route("/poll", func(r chi.Router) {
		r.Use(userMiddleware)
		r.Get("/", pollHandler.GetPollHandler)
		r.With(middleware.StrictRateLimitMiddleware).Post("/vote", pollHandler.VoteHandler)
	})

	dailyPuzzleService := services.NewDailyPuzzleService(config.DB)
	dailyBudget := services.NewDailyBudget(config.DB, config.Redis)
	dailyGameService := &services.DailyGameService{
		DB:      config.DB,
		Puzzles: dailyPuzzleService,
		AI:      services.NewClaudeAnswerer(),
		Budget:  dailyBudget,
	}
	dailyHandler := &handlers.DailyHandler{Service: dailyGameService}
	r.Route("/daily", func(r chi.Router) {
		r.Use(userMiddleware)
		r.Get("/", dailyHandler.StateHandler)
		r.Get("/stats", dailyHandler.StatsHandler)
		r.With(middleware.StrictRateLimitMiddleware).Post("/question", dailyHandler.AskHandler)
		r.With(middleware.StrictRateLimitMiddleware).Post("/guess", dailyHandler.GuessHandler)
	})

	r.With(optionalUserMiddleware).Get("/profiles/{id}", socialHandler.GetProfileHandler)

	r.Route("/follows", func(r chi.Router) {
		r.Use(userMiddleware)
		r.Get("/", socialHandler.FollowFeedHandler)
		r.Post("/{id}", socialHandler.FollowHandler)
		r.Delete("/{id}", socialHandler.UnfollowHandler)
	})

	r.Route("/friends", func(r chi.Router) {
		r.Use(userMiddleware)
		r.Get("/", socialHandler.ListFriendsHandler)
		r.Get("/relationship/{id}", socialHandler.RelationshipHandler)
		r.Delete("/{id}", socialHandler.RemoveFriendHandler())
		r.Delete("/requests/{id}", socialHandler.CancelFriendRequestHandler())

		r.Group(func(r chi.Router) {
			r.Use(middleware.StrictRateLimitMiddleware)
			r.Post("/requests", socialHandler.SendFriendRequestHandler)
			r.Post("/requests/{id}/accept", socialHandler.AcceptFriendHandler())
			r.Post("/requests/{id}/decline", socialHandler.DeclineFriendHandler())
		})
	})

	r.Route("/invites", func(r chi.Router) {
		r.Use(userMiddleware)
		r.Use(middleware.StrictRateLimitMiddleware)
		r.Post("/", socialHandler.SendInviteHandler)
		r.Post("/{id}/accept", socialHandler.AcceptInviteHandler)
		r.Post("/{id}/decline", socialHandler.DeclineInviteHandler)
	})

	r.Post("/contact", contactHandler.SendContactHandler)

	r.Get("/ws", wsHandler.HandleWebSocket)
	r.Get("/presence/ws", presenceWSHandler.ServeHTTP)

	accountDeletionService := &services.AccountDeletionService{DB: config.DB, Images: imageCleaner, Cache: setCache}
	adminHandler := &handlers.AdminHandler{DB: config.DB, Cache: setCache, Redis: config.Redis, Players: playerService, Accounts: accountDeletionService, Daily: dailyPuzzleService, Budget: dailyBudget, History: &services.DailyHistoryService{DB: config.DB}}
	r.With(middleware.AdminMiddleware).Get("/admin-ui", adminHandler.ServeUI)
	r.Route("/admin", func(r chi.Router) {
		r.Use(middleware.AdminMiddleware)
		r.Get("/stats", adminHandler.GetStats)
		r.Get("/users", adminHandler.ListUsers)
		r.Get("/users/{id}/sets", adminHandler.GetUserSets)
		r.Get("/users/{id}/deletion-preview", adminHandler.DeletionPreview)
		r.Delete("/users/{id}", adminHandler.DeleteUser)
		r.Get("/lobbies", adminHandler.ListLobbies)
		r.Delete("/lobbies/{id}", adminHandler.DeleteLobby)
		r.Get("/reports", adminHandler.ListReports)
		r.Get("/sets/{id}", adminHandler.GetSet)
		r.Get("/sets/{id}/daily-characters", adminHandler.GetSetDailyCharacters)
		r.Delete("/sets/{id}", adminHandler.DeleteSet)
		r.Post("/sets/{id}/make-private", adminHandler.MakeSetPrivate)
		r.Post("/sets/{id}/clear-reports", adminHandler.ClearReports)
		r.Get("/poll", adminHandler.GetPollResults)
		r.Get("/daily", adminHandler.GetDaily)
		// Static "today" route, registered before the {date} routes.
		r.Post("/daily/today/replace", adminHandler.ReplaceTodayDaily)
		r.Put("/daily/{date}", adminHandler.ScheduleDaily)
		r.Delete("/daily/{date}", adminHandler.ClearDaily)
		r.Post("/daily/{date}/reroll", adminHandler.RerollDaily)
		r.Get("/daily/history", adminHandler.ListDailyHistory)
		r.Get("/daily/history/sets", adminHandler.DailyHistorySets)
		r.Get("/daily/history/ai", adminHandler.DailyHistoryAI)
		r.Get("/daily/history/{date}", adminHandler.GetDailyHistoryDay)
		r.Post("/daily/history/{date}/flags", adminHandler.FlagDailyAnswer)
		r.Delete("/daily/history/{date}/flags", adminHandler.UnflagDailyAnswer)
	})

	umamiTarget := os.Getenv("UMAMI_URL")
	if umamiTarget == "" {
		umamiTarget = "http://umami:3000"
	}
	analyticsCollectProxy := handlers.NewAnalyticsProxyHandler(umamiTarget, "/analytics-collect")
	r.Get("/analytics-collect/script.js", analyticsCollectProxy.ServeHTTP)
	r.Post("/analytics-collect/api/send", analyticsCollectProxy.ServeHTTP)
}
