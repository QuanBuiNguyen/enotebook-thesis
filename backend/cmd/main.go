package main

import (
	// Nhúng cơ sở dữ liệu múi giờ vào binary: image runtime tối giản có thể không
	// có tzdata, khi đó time.LoadLocation("Asia/Ho_Chi_Minh") thất bại và hạn có
	// kiểu không lưu được. Nhúng sẵn tốn ~450 KB, đổi lại không phụ thuộc máy chủ.
	"cohere-stt-backend/internal/config"
	"cohere-stt-backend/internal/database"
	"cohere-stt-backend/internal/handlers"
	"cohere-stt-backend/internal/logging"
	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"
	"cohere-stt-backend/internal/stt"
	"context"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	pprof "net/http/pprof"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/websocket/v2"
	"gorm.io/gorm"
)

func main() {
	cfg := config.LoadConfig()

	// Thiết lập log có cấu trúc TRƯỚC mọi dòng log: `log.Printf` cũ được nối vào
	// slog nên không phải sửa hàng trăm chỗ gọi; mức và định dạng đổi bằng
	// LOG_LEVEL / LOG_FORMAT (xem internal/logging).
	logger := logging.Setup(cfg.LogFormat, cfg.LogLevel)
	logger.Info("khởi động backend", "version", database.EffectiveAppVersion(), "log_format", logging.ParseFormat(cfg.LogFormat), "log_level", cfg.LogLevel)

	log.Printf("Starting E-Notebook Backend...")
	log.Printf("  Port: %d", cfg.Port)
	log.Printf("  Database: %s", cfg.DatabasePath)
	log.Printf("  STT Service: %s", cfg.STTServiceURL)
	log.Printf("  STT WebSocket: %s", cfg.STTWSURL)

	db := database.InitDB(cfg.DatabasePath)
	defer database.CloseDB(db)

	authService := services.NewAuthService(cfg.JWTSecret)
	// Token mang phiên bản phiên; middleware đối chiếu với DB nên đổi mật khẩu /
	// vai trò / xoá tài khoản là vô hiệu hoá token cũ thật sự (W02).
	authService.SetSessionLookup(func(userID uint) (int, bool, error) {
		var row struct {
			ID             uint
			SessionVersion int
		}
		if err := db.Model(&models.User{}).Select("id", "session_version").First(&row, userID).Error; err != nil {
			return 0, false, err
		}
		return row.SessionVersion, true, nil
	})
	userService := services.NewUserService(db, authService)
	orgService := services.NewOrgService(db)
	meetingService := services.NewMeetingServiceWithStorage(db, cfg.UploadDir)
	noteService := services.NewNoteService(db)
	statsService := services.NewStatsService(db)
	fileService := services.NewFileService(db, cfg.UploadDir)
	asrConfigService := services.NewAsrConfigService(db)
	aiProviderService := services.NewAIProviderService(db, cfg.AIBaseURL, cfg.AIAPIKey, cfg.AIModel)
	// Mã hoá API key at rest (W05). Không cấu hình khoá thì giữ nguyên hành vi cũ
	// và cảnh báo, để môi trường phát triển không bị chặn.
	secretBox, secretErr := services.NewSecretBox(cfg.SecretKey)
	if secretErr != nil {
		log.Fatalf("Cấu hình khoá bí mật không hợp lệ: %v", secretErr)
	}
	if secretBox.Enabled() {
		aiProviderService.SetSecretBox(secretBox)
		if n, err := aiProviderService.EncryptExistingKeys(); err != nil {
			log.Printf("Di trú mã hoá API key thất bại: %v", err)
		} else if n > 0 {
			log.Printf("Di trú mã hoá: đã mã hoá %d API key đang ở dạng chữ thường", n)
		}
	} else {
		log.Println("CẢNH BÁO: chưa cấu hình ENOTE_SECRET_KEY/ENOTE_SECRET_KEY_FILE — API key của AI provider vẫn lưu dạng chữ thường.")
	}
	aiService := services.NewAIService(aiProviderService)
	// W07: định tuyến gọi AI theo policy dữ liệu (local_only/hybrid) với fallback,
	// circuit breaker và deadline tổng.
	aiRouterCfg := services.AIRouterConfigFromEnv(os.Getenv)
	aiCallRouter := services.NewAICallRouter(aiProviderService, nil, aiRouterCfg)
	aiService.SetCallRouter(aiCallRouter)
	log.Printf("Định tuyến AI: policy=%s, tối đa %d lần thử, timeout mỗi lần %s, deadline %s",
		aiRouterCfg.Policy, aiRouterCfg.MaxAttempts, aiRouterCfg.AttemptTimeout, aiRouterCfg.TotalDeadline)
	aiService.SetTemplateService(services.NewSummaryTemplateService(db))
	speakerMemoryService := services.NewSpeakerMemoryService(db, cfg.ChromaURL, cfg.ChromaCollection, cfg.ChromaTenant, cfg.ChromaDatabase, cfg.ChromaToken)
	sttClient := stt.NewSTTClient(cfg.STTServiceURL, cfg.STTWSURL, cfg.STTUseSecure)

	var count int64
	db.Exec("DROP INDEX IF EXISTS idx_users_email")

	db.Model(&models.Org{}).Count(&count)
	if count == 0 {
		log.Println("Seeding default organization...")
		if _, err := orgService.CreateOrg("Đơn vị mặc định", "Đơn vị mặc định của hệ thống"); err != nil {
			log.Printf("Failed to seed default organization: %v", err)
		}
	}

	db.Model(&models.User{}).Where("full_name = '' OR full_name IS NULL").Update("full_name", gorm.Expr("username"))
	db.Model(&models.User{}).Where("role = ?", "user").Update("role", "member")
	db.Model(&models.User{}).Where("username = ?", "admin").Updates(map[string]interface{}{
		"full_name": "Quản trị hệ thống",
		"role":      "admin",
		"org_id":    1,
	})
	db.Model(&models.Meeting{}).Where("user_id = ?", 0).Update("user_id", 1)

	bootstrap, err := services.EnsureBootstrapAdmin(db, userService, cfg.AdminBootstrapPassword)
	if err != nil {
		// Không tạo tài khoản quản trị được thì phải dừng hẳn: chạy tiếp với hệ
		// thống không có quản trị còn tệ hơn là dừng để vận hành xử lý (W02).
		log.Fatalf("Bootstrap tài khoản quản trị thất bại: %v", err)
	}
	if bootstrap.Created {
		if bootstrap.Password != "" {
			log.Println("======================================================================")
			log.Println("TÀI KHOẢN QUẢN TRỊ ĐƯỢC TẠO VỚI MẬT KHẨU NGẪU NHIÊN — CHỈ HIỆN MỘT LẦN")
			log.Printf("  username: admin")
			log.Printf("  password: %s", bootstrap.Password)
			log.Println("  Hãy đổi mật khẩu ngay sau lần đăng nhập đầu tiên.")
			log.Println("======================================================================")
		} else {
			log.Println("Tài khoản quản trị đã được tạo theo mật khẩu bootstrap từ cấu hình.")
		}
	}

	if err := asrConfigService.EnsureDefaultsForAllUsers(); err != nil {
		log.Printf("Failed to seed default ASR configs: %v", err)
	}
	if err := aiProviderService.EnsureDefaultsForAllUsers(); err != nil {
		log.Printf("Failed to seed default AI provider configs: %v", err)
	}

	userHandler := handlers.NewUserHandler(userService, authService)
	orgHandler := handlers.NewOrgHandler(orgService)
	folderHandler := handlers.NewFolderHandler(meetingService)
	// W05 (phần còn lại) — giới hạn tần suất theo IP (đăng nhập) và theo người dùng
	// (upload, tác vụ AI). RATE_LIMIT_ENABLED=0 là đường lùi: max=0 ⇒ không chặn.
	limiters := map[string]*services.RateLimiter{}
	if cfg.RateLimitEnabled {
		limiters["login"] = services.NewRateLimiter(cfg.LogInRateLimit, time.Duration(cfg.LoginRateWindowSeconds)*time.Second)
		// Lớp thứ hai theo IP kết nối thật (không lấy từ header ⇒ không giả được).
		limiters["login_ip"] = services.NewRateLimiter(cfg.LoginIPRateLimit, time.Duration(cfg.LoginRateWindowSeconds)*time.Second)
		limiters["upload"] = services.NewRateLimiter(cfg.UploadRateLimit, time.Duration(cfg.UploadRateWindowSeconds)*time.Second)
		limiters["ai"] = services.NewRateLimiter(cfg.AIRateLimit, time.Duration(cfg.AIRateWindowSeconds)*time.Second)
	} else {
		log.Printf("Giới hạn tần suất đang TẮT (RATE_LIMIT_ENABLED=0)")
	}
	observabilityHandler := handlers.NewObservabilityHandler(limiters)
	// PUBLIC STT — một đầu API cho hệ thống ngoài (crawl): ASR + thêm dấu câu bằng LLM nội bộ,
	// KHÔNG tạo cuộc họp, KHÔNG ghi lịch sử.
	publicTranscribeHandler := handlers.NewPublicTranscribeHandler(
		cfg.STTServiceURL, cfg.PublicSTTLLMURL, cfg.PublicSTTLLMKey, cfg.PublicSTTLLMModel)
	// Khoá API cho hệ thống ngoài: chỉ lưu bản băm, admin cấp/thu hồi.
	apiKeyHandler := handlers.NewAPIKeyHandler(db)
	// Realtime cho hệ thống ngoài (kiểu "mic tìm kiếm"): PCM thô vào, chữ ra.
	publicRealtimeHandler := handlers.NewPublicRealtimeHandler(db, sttClient, cfg.JWTSecret, publicTranscribeHandler)

	meetingHandler := handlers.NewMeetingHandler(meetingService, sttClient, asrConfigService, aiService, speakerMemoryService, fileService)
	meetingHandler.SetDB(db)
	// W12 (giao diện): màn Thùng rác dùng lại đúng dịch vụ cuộc họp.
	trashHandler := handlers.NewTrashHandler(meetingService)
	workerCtx, cancelWorker := context.WithCancel(context.Background())
	defer cancelWorker()
	go meetingHandler.RunTaskReconciler(workerCtx)
	// ── W05 (phần còn lại) — HÀNG ĐỢI TÁC VỤ NỀN CÓ TRẦN ──
	// Trước đây việc nền (xử lý âm thanh/AI, dọn file) gọi thẳng bằng `go func()`
	// nên số goroutine tỉ lệ với số yêu cầu: một đợt tải lớn có thể làm phình bộ
	// nhớ (mỗi việc giữ segments/transcript) và dồn GPU. Hàng đợi đặt trần cho số
	// việc CHẠY ĐỒNG THỜI và số việc CHỜ; khi đầy thì từ chối bằng lỗi có mã máy
	// đọc được (`queue_full`) thay vì chặn vô hạn.
	jobQueue := services.NewBoundedQueue(services.BoundedQueueConfig{
		Name:           "background",
		MaxConcurrency: cfg.JobQueueConcurrency,
		MaxPending:     cfg.JobQueuePending,
		MaxAttempts:    cfg.JobQueueMaxAttempts,
		RetryBaseDelay: time.Duration(cfg.JobQueueRetryBaseMS) * time.Millisecond,
		JobTimeout:     time.Duration(cfg.JobQueueJobTimeoutSeconds) * time.Second,
	})
	// Hàng đợi theo vòng đời tiến trình: huỷ workerCtx là mọi worker dừng và việc
	// đang chạy nhận ctx huỷ (tắt máy gọn).
	jobQueue.Start(workerCtx)
	if cfg.JobQueueMaintenanceEnabled {
		// Việc nền định kỳ chạy QUA hàng đợi: dọn các dòng cleanup_tasks đã xong quá
		// lâu (hàm PurgeCompletedCleanupTasks trước đây chưa được nối vào luồng nào
		// nên bảng cứ phình). Tham số 0 = dùng mặc định 7 ngày của hàm.
		jobQueue.ScheduleEvery(workerCtx, "don-dong-cleanup-da-xong",
			time.Duration(cfg.JobQueueMaintenanceHours)*time.Hour,
			func(context.Context) error {
				removed, err := meetingService.PurgeCompletedCleanupTasks(0)
				if err != nil {
					return err
				}
				if removed > 0 {
					log.Printf("Hàng đợi nền: đã dọn %d dòng cleanup_tasks đã xong", removed)
				}
				return nil
			}, true, time.Duration(cfg.JobQueueWaitMS)*time.Millisecond)
	} else {
		log.Printf("Việc nền định kỳ dọn cleanup_tasks đang TẮT (JOB_QUEUE_MAINTENANCE_ENABLED=0)")
	}
	jobQueue.LogStats()
	// Nối hàng đợi vào đúng nơi PHÁT SINH việc nền: tóm tắt sau gỡ băng/ASR không còn
	// chạy bằng goroutine rời nên số việc nặng chạy đồng thời luôn có trần, và
	// /api/metrics phản ánh được đang chạy/đang chờ/bao nhiêu việc bị từ chối.
	meetingHandler.SetJobQueue(jobQueue)
	observabilityHandler.SetJobQueue(jobQueue)
	// Hàng đợi dọn file (W03): chạy một vòng ngay khi khởi động rồi lặp lại,
	// để file của các lần xoá trước (kể cả lần bị lỗi tạm thời) không bị bỏ quên.
	meetingService.StartCleanupWorker(workerCtx, 0)
	// W12: purge theo lịch cho thùng rác. TRASH_RETENTION_DAYS=0 (mặc định) thì
	// vòng lặp không xoá gì — không tự áp retention lên dữ liệu cũ.
	meetingService.StartTrashPurgeWorker(workerCtx, 6*time.Hour, services.TrashPolicyFromDays(cfg.TrashRetentionDays))
	noteHandler := handlers.NewNoteHandler(noteService, meetingService)
	statsHandler := handlers.NewStatsHandler(statsService, cfg.STTServiceURL)
	fileHandler := handlers.NewFileHandler(fileService)
	asrConfigHandler := handlers.NewAsrConfigHandler(asrConfigService)
	aiProviderHandler := handlers.NewAIProviderHandler(aiProviderService)
	settingsHandler := handlers.NewSettingsHandler()
	translationClient := services.NewTranslationClientWithToken(cfg.TranslationServiceURL, cfg.TranslationServiceToken)
	utilitiesHandler := handlers.NewUtilitiesHandler(db, aiService, translationClient)
	templateHandler := handlers.NewSummaryTemplateHandler(services.NewSummaryTemplateService(db))
	chatHandler := handlers.NewChatHandler(services.NewMeetingChatService(db, meetingService, aiService))

	app := fiber.New(fiber.Config{
		BodyLimit: cfg.MaxUploadMB * 1024 * 1024,
		// Panic trong handler mặc định làm fasthttp đóng connection đột ngột
		// → nginx trả 502 không thông tin. Recover trả 500 + log stack.
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			code := fiber.StatusInternalServerError
			if e, ok := err.(*fiber.Error); ok {
				code = e.Code
			}
			// Trả kèm mã tương quan để người dùng đọc được con số này cho quản trị
			// viên, thay vì chỉ "lỗi hệ thống".
			return c.Status(code).JSON(fiber.Map{
				"error":      err.Error(),
				"request_id": handlers.RequestIDFrom(c),
			})
		},
	})

	app.Use(func(c *fiber.Ctx) error {
		defer func() {
			if r := recover(); r != nil {
				requestID := handlers.RequestIDFrom(c)
				slog.Error("panic trong handler",
					"request_id", requestID,
					"method", c.Method(),
					"path", c.Path(),
					"panic", fmt.Sprint(r),
					"stack", string(debug.Stack()),
				)
				_ = c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
					"error":      "lỗi hệ thống nội bộ",
					"request_id": requestID,
				})
			}
		}()
		return c.Next()
	})
	// Một dòng log cho mỗi request, kèm mã tương quan và đã che bí mật; số liệu vận
	// hành được đếm trong cùng middleware.
	app.Use(handlers.RequestContext(cfg.LogRequests))
	app.Use(cors.New(cors.Config{
		AllowOrigins: cfg.AllowedOrigins,
		AllowMethods: "GET,POST,PUT,DELETE,OPTIONS",
		AllowHeaders: "Origin, Content-Type, Accept, Authorization",
	}))

	// /health là endpoint công khai duy nhất nói được bản đang chạy là bản nào (F-W00-03).
	versionHandler := handlers.NewVersionHandler(db)
	app.Get("/health", versionHandler.Health)

	api := app.Group("/api")
	{
		// Đăng nhập: giới hạn theo IP + tên đăng nhập; thành công thì xoá lịch sử đếm.
		api.Post("/login",
			handlers.RateLimited(limiters["login"], "login", handlers.LoginKey, false),
			handlers.RateLimited(limiters["login_ip"], "login_ip", handlers.SocketIPKey, false),
			handlers.ResetLimitOnSuccess(limiters["login"], handlers.LoginKey),
			userHandler.Login)

		// PUBLIC: hệ thống ngoài (crawl) gọi trực tiếp, không cần tài khoản.
		// Giới hạn theo IP để một máy không nuốt hết GPU.
		api.Post("/v1/transcribe",
			handlers.APIKeyAuthLoose(db),
			handlers.RateLimited(limiters["upload"], "public_transcribe", handlers.PublicAPIKey, false),
			publicTranscribeHandler.Transcribe)

		// Realtime cho hệ thống ngoài: khoá API qua query (trình duyệt không đặt được header cho WS).
		// Giới hạn theo khoá, KHÔNG ghi gì vào CSDL.
		api.Get("/v1/ws/transcribe", websocket.New(publicRealtimeHandler.Stream))

		protected := api.Group("/", handlers.AuthMiddleware(authService))
		admin := protected.Group("/")
		requireAdmin := handlers.RequireRole("admin")

		protected.Get("/user-configs", asrConfigHandler.GetConfigs)
		protected.Post("/user-configs", asrConfigHandler.CreateConfig)
		protected.Get("/user-configs/default", asrConfigHandler.GetDefaultConfig)
		protected.Get("/user-configs/:id", asrConfigHandler.GetConfig)
		protected.Put("/user-configs/:id", asrConfigHandler.UpdateConfig)
		protected.Delete("/user-configs/:id", asrConfigHandler.DeleteConfig)
		protected.Post("/user-configs/:id/default", asrConfigHandler.SetDefaultConfig)

		protected.Get("/asr-configs/page", asrConfigHandler.GetSettingsPage)
		protected.Get("/asr-configs/new", asrConfigHandler.GetNewConfigForm)
		protected.Get("/asr-configs/:id/edit", asrConfigHandler.GetEditConfigForm)
		protected.Get("/asr-configs", asrConfigHandler.GetConfigs)
		protected.Post("/asr-configs", asrConfigHandler.CreateConfig)
		protected.Get("/asr-configs/default", asrConfigHandler.GetDefaultConfig)
		protected.Get("/asr-configs/:id", asrConfigHandler.GetConfig)
		protected.Put("/asr-configs/:id", asrConfigHandler.UpdateConfig)
		protected.Delete("/asr-configs/:id", asrConfigHandler.DeleteConfig)
		protected.Post("/asr-configs/:id/default", asrConfigHandler.SetDefaultConfig)
		protected.Post("/asr-configs/:id/default-file", asrConfigHandler.SetDefaultFileConfig)
		protected.Post("/asr-configs/:id/default-realtime", asrConfigHandler.SetDefaultRealtimeConfig)
		protected.Post("/asr-configs/preset-meeting-room", asrConfigHandler.ApplyMeetingRoomPreset)

		protected.Get("/ai-providers/page", aiProviderHandler.GetSettingsPage)
		protected.Get("/ai-providers/new", aiProviderHandler.GetNewProviderForm)
		protected.Get("/ai-providers/:id/edit", aiProviderHandler.GetEditProviderForm)
		protected.Post("/ai-providers/test", aiProviderHandler.TestProviderForm)
		protected.Post("/ai-providers/:id/test", aiProviderHandler.TestSavedProvider)
		protected.Post("/ai-providers", aiProviderHandler.CreateProvider)
		protected.Put("/ai-providers/:id", aiProviderHandler.UpdateProvider)
		protected.Delete("/ai-providers/:id", aiProviderHandler.DeleteProvider)
		protected.Post("/ai-providers/:id/default", aiProviderHandler.SetDefaultProvider)

		admin.Post("/register", requireAdmin, userHandler.Register)
		// W05: số liệu vận hành (chỉ admin) — chỉ số đếm, không có nội dung người dùng.
		admin.Get("/metrics", requireAdmin, observabilityHandler.GetMetrics)

		admin.Get("/users/management", requireAdmin, userHandler.GetUsersPage)
		admin.Get("/users/table", requireAdmin, userHandler.GetUsersTable)
		admin.Get("/users/new", requireAdmin, userHandler.GetNewUserForm)
		admin.Get("/users/:id/edit", requireAdmin, userHandler.GetEditUserForm)
		admin.Get("/users", requireAdmin, userHandler.GetUsers)
		admin.Get("/users/:id", requireAdmin, userHandler.GetUser)
		admin.Put("/users/:id", requireAdmin, userHandler.UpdateUser)
		admin.Delete("/users/:id", requireAdmin, userHandler.DeleteUser)

		admin.Get("/orgs/management", requireAdmin, orgHandler.GetOrgsPage)
		admin.Get("/orgs/table", requireAdmin, orgHandler.GetOrgsTable)
		admin.Get("/orgs/new", requireAdmin, orgHandler.GetNewOrgForm)
		admin.Get("/orgs/:id/edit", requireAdmin, orgHandler.GetEditOrgForm)
		admin.Get("/orgs", requireAdmin, orgHandler.GetOrgs)
		admin.Post("/orgs", requireAdmin, orgHandler.CreateOrg)
		admin.Get("/orgs/:id", requireAdmin, orgHandler.GetOrg)
		admin.Put("/orgs/:id", requireAdmin, orgHandler.UpdateOrg)
		admin.Delete("/orgs/:id", requireAdmin, orgHandler.DeleteOrg)

		protected.Get("/stats/dashboard", statsHandler.GetDashboardStats)
		protected.Get("/system/stt/health", statsHandler.GetSTTHealth)
		admin.Get("/system/version", versionHandler.Version)
		protected.Get("/system/stt/metrics", statsHandler.GetSTTMetrics)
		protected.Get("/system/settings", settingsHandler.GetSettingsPage)
		// Giọng mẫu (nhận diện người nói) — đăng ký bằng ghi âm trực tiếp hoặc tệp ghi âm.
		// Mảnh HTML của màn Giọng mẫu: sidebar gọi đường này qua hx-get.
		// Đếm lượt bấm màn chi tiết — dụng cụ TẠM, tự tắt sau 7 ngày (ui_click_handler.go).
		// Công tắc tóm tắt tự động + vết kiểm (4 trường) — quyết định về DỮ LIỆU.
		protected.Post("/meetings/:id/ai-auto", meetingHandler.SetMeetingAIAuto)
		protected.Get("/meetings/:id/ai-audit", meetingHandler.GetMeetingAIAudit)
		admin.Put("/orgs/ai-auto-default", requireAdmin, meetingHandler.SetOrgAIAutoDefault)
		protected.Post("/ui/click", meetingHandler.RecordUIClick)
		// Khoá API cho hệ thống ngoài (tạo = hiện khoá một lần, thu hồi = tức thì).
		admin.Post("/api-keys", requireAdmin, apiKeyHandler.Create)
		admin.Get("/api-keys", requireAdmin, apiKeyHandler.List)
		admin.Delete("/api-keys/:id", requireAdmin, apiKeyHandler.Revoke)
		admin.Get("/ui/clicks", requireAdmin, meetingHandler.ListUIClicks)
		admin.Delete("/ui/clicks", requireAdmin, meetingHandler.PurgeUIClicks)
		protected.Get("/speakers/page", meetingHandler.GetVoiceprintsPage)
		protected.Get("/speakers/rows", meetingHandler.GetVoiceprintRows)
		protected.Get("/speakers/:id/sample-info", meetingHandler.GetVoiceprintSampleInfo)
		protected.Get("/speakers/:id/sample", meetingHandler.GetVoiceprintSample)
		protected.Delete("/speakers/:id/row", meetingHandler.DeleteVoiceprintRow)
		admin.Get("/speakers", requireAdmin, meetingHandler.ListSpeakers)
		admin.Post("/speakers/enroll-sample", requireAdmin, meetingHandler.EnrollSpeakerSample)
		admin.Post("/speakers/:id/backfill-realtime", requireAdmin, meetingHandler.BackfillRealtimeEmbedding)
		admin.Delete("/speakers/:id", requireAdmin, meetingHandler.DeleteSpeakerProfile)
		protected.Get("/utilities/translate", utilitiesHandler.GetTranslatePage)
		protected.Post("/utilities/translate", utilitiesHandler.Translate)
		protected.Get("/utilities/translate/history", utilitiesHandler.GetTranslateHistory)
		protected.Get("/utilities/translate/history/:id", utilitiesHandler.GetTranslateHistoryItem)
		protected.Delete("/utilities/translate/history", utilitiesHandler.ClearTranslateHistory)
		protected.Delete("/utilities/translate/history/:id", utilitiesHandler.DeleteTranslateHistoryItem)

		// Upload: giới hạn theo NGƯỜI DÙNG (không chỉ theo IP — nhiều người cùng một
		// văn phòng dùng chung IP nên giới hạn theo IP sẽ chặn oan cả đơn vị).
		protected.Post("/files/upload",
			handlers.RateLimited(limiters["upload"], "upload", handlers.AuthenticatedKey, false),
			fileHandler.UploadFile)
		protected.Get("/files/:id", fileHandler.DownloadFile)
		protected.Get("/files/:id/stream", fileHandler.StreamFile)

		protected.Get("/meetings", meetingHandler.GetMeetings)
		protected.Get("/meetings/dashboard", meetingHandler.GetDashboard)
		// W10: đặt TRƯỚC các đường /meetings/:id để "attention" không bị hiểu là :id.
		protected.Get("/meetings/attention", meetingHandler.GetAttentionPanel)
		protected.Get("/meetings/new", meetingHandler.GetNewMeetingForm)
		protected.Get("/meetings/table", meetingHandler.GetMeetingsTable)
		// Trang danh sách riêng: Tổng quan không còn gánh danh sách (xem GetMeetingsPage).
		protected.Get("/meetings/page", meetingHandler.GetMeetingsPage)
		protected.Get("/meetings/stats", meetingHandler.GetStats)
		protected.Post("/meetings", meetingHandler.CreateMeeting)
		// W12 — thùng rác: xem, khôi phục, xoá vĩnh viễn (xoá thường nay vào thùng rác).
		// Phải đứng TRƯỚC "/meetings/:id": Fiber khớp theo thứ tự đăng ký, nếu không
		// "trash" sẽ bị nhận là :id và trả 404 Meeting not found.
		protected.Get("/meetings/trash", meetingHandler.ListTrashedMeetings)
		protected.Post("/meetings/restore", meetingHandler.RestoreMeetings)
		protected.Post("/meetings/purge", meetingHandler.PurgeMeetings)
		protected.Get("/meetings/:id", meetingHandler.GetMeeting)
		protected.Get("/meetings/:id/edit", meetingHandler.GetEditMeetingForm)
		protected.Get("/meetings/:id/detail", meetingHandler.GetMeetingDetail)
		protected.Get("/meetings/:id/export", meetingHandler.ExportDocx)
		protected.Put("/meetings/:id", meetingHandler.UpdateMeeting)
		protected.Delete("/meetings/:id", meetingHandler.DeleteMeeting)
		protected.Post("/meetings/bulk-delete", meetingHandler.BulkDeleteMeetings)
		// W12 — thư mục cá nhân: xếp cuộc họp vào thư mục (chưa có chia sẻ/ACL).
		// W11 — số liệu phiên thu âm (mất/trùng gói, lệch thời gian).
		protected.Get("/recordings/sessions", meetingHandler.ListRecordingSessions)

		protected.Get("/folders", folderHandler.ListFolders)
		// Đặt TRƯỚC các đường có tham số để "/folders/shared" không bị hiểu là :id.
		protected.Get("/folders/shared", folderHandler.ListSharedFolders)
		protected.Post("/folders", folderHandler.CreateFolder)
		protected.Patch("/folders/:id", folderHandler.RenameFolder)
		protected.Delete("/folders/:id", folderHandler.DeleteFolder)
		protected.Put("/folders/:id/meetings", folderHandler.AssignMeetings)
		// W12 — chia sẻ thư mục trong cùng tổ chức (view < comment < edit; thu hồi tức thì).
		protected.Get("/folders/:id/shares", folderHandler.ListFolderShares)
		protected.Post("/folders/:id/shares", folderHandler.ShareFolder)
		protected.Delete("/folders/:id/shares/:userId", folderHandler.RevokeFolderShare)
		// W12 (bước 4): đường HTML cho HTMX — gọi lại ĐÚNG hai hàm dịch vụ ở trên.
		protected.Get("/folders/:id/shares/page", folderHandler.GetFolderSharesPage)
		protected.Post("/folders/:id/shares/form", folderHandler.GrantFolderShareForm)
		protected.Post("/folders/:id/shares/:userId/revoke", folderHandler.RevokeFolderShareForm)
		protected.Get("/search/transcripts", meetingHandler.SearchTranscripts)

		protected.Post("/meetings/transcribe", meetingHandler.TranscribeAudio)
		protected.Post("/meetings/transcribe-async", meetingHandler.TranscribeAudioAsync)
		protected.Get("/meetings/:id/status", meetingHandler.GetMeetingStatus)
		protected.Post("/meetings/:id/retranscribe", meetingHandler.RetranscribeMeeting)
		protected.Get("/transcription/:id", meetingHandler.GetTranscription)
		protected.Post("/correction", meetingHandler.SubmitCorrection)
		protected.Post("/correction/segment", meetingHandler.SubmitSegmentCorrection)
		protected.Post("/correction/ai-correct/:meetingId", meetingHandler.AICorrectTranscript)
		// protected.Get("/corrections/dataset/export", meetingHandler.ExportCorrectionDataset) // hidden 2026-07-25: deferred
		protected.Post("/transcripts/:id/document", meetingHandler.SaveTranscriptDocument)
		protected.Get("/meetings/:id/summary", meetingHandler.GetSummary)
		protected.Post("/meetings/:id/summary",
			handlers.RateLimited(limiters["ai"], "ai", handlers.OrgKey, true),
			meetingHandler.SaveAISummary)
		protected.Put("/meetings/:id/summary", meetingHandler.UpdateAISummary)
		// Đánh dấu "đã kiểm" cho biên bản: KHÔNG đi qua bộ giới hạn tần suất của AI vì đây
		// không phải lời gọi AI (chỉ ghi một cột trạng thái).
		protected.Post("/meetings/:id/summary/review", meetingHandler.MarkAISummaryReviewed)
		// W08 — lịch sử và so sánh phiên bản bản ghi.
		protected.Get("/meetings/:id/revisions", meetingHandler.GetMeetingRevisions)
		protected.Get("/meetings/:id/revisions/diff", meetingHandler.GetRevisionDiff)
		protected.Get("/meetings/:id/action-items", meetingHandler.GetActionItems)
		protected.Put("/me/password", userHandler.ChangePassword)
		protected.Get("/meetings/:id/speakers", meetingHandler.GetSpeakerList)
		protected.Get("/meetings/:id/turns", meetingHandler.GetTurns)
		protected.Get("/meetings/:id/attendees", meetingHandler.GetAttendees)
		protected.Put("/meetings/:id/speakers", meetingHandler.UpdateSpeaker)
		protected.Post("/meetings/:id/speakers/enroll", meetingHandler.EnrollSpeaker)

		protected.Get("/meetings/:id/notes", noteHandler.ListNotes)
		protected.Post("/meetings/:id/notes", noteHandler.CreateNote)
		protected.Put("/notes/:id", noteHandler.UpdateNote)
		protected.Delete("/notes/:id", noteHandler.DeleteNote)
		protected.Get("/summary-templates", templateHandler.List)
		protected.Post("/summary-templates", templateHandler.Create)
		protected.Put("/summary-templates/:id", templateHandler.Update)
		protected.Delete("/summary-templates/:id", templateHandler.Delete)
		protected.Post("/summary-templates/:id/default", templateHandler.SetDefault)
		// Tác vụ AI: giới hạn theo người dùng + tổ chức, đồng thời đếm kết quả.
		protected.Post("/chat/meetings",
			handlers.RateLimited(limiters["ai"], "ai", handlers.OrgKey, true),
			chatHandler.Ask)
		protected.Patch("/action-items/:id", meetingHandler.ToggleActionItem)
		// W12: gán người phụ trách / đặt hạn có kiểu (dữ liệu người dùng nhập).
		protected.Put("/action-items/:id", meetingHandler.UpdateActionItem)

		protected.Get("/ws/transcribe", websocket.New(meetingHandler.StreamTranscription))
		protected.Get("/ws/watch", websocket.New(meetingHandler.WatchRoom))
	}

	app.Get("/favicon.ico", func(c *fiber.Ctx) error {
		return c.SendStatus(204)
	})
	app.Get("/sw.js", func(c *fiber.Ctx) error {
		c.Set("Cache-Control", "no-cache")
		return c.SendFile("./public/static/sw.js")
	})
	// ── W09 — URL UI xem được (deep link/reload/Back-Forward) ──
	// Mỗi view có một đường dẫn ổn định; cùng đường dẫn trả khung (điều hướng đầy đủ)
	// hoặc mảnh HTML (HTMX). Phải đăng ký TRƯỚC app.Static để không bị coi là tệp tĩnh.
	uiPage := func(fragment fiber.Handler) fiber.Handler {
		return handlers.UIPage(authService, fragment, false, cfg.UIRoutesEnabled)
	}
	uiAdminPage := func(fragment fiber.Handler) fiber.Handler {
		return handlers.UIPage(authService, fragment, true, cfg.UIRoutesEnabled)
	}
	app.Get("/dashboard", uiPage(meetingHandler.GetDashboard))
	app.Get("/translate", uiPage(utilitiesHandler.GetTranslatePage))
	app.Get("/asr-configs", uiPage(asrConfigHandler.GetSettingsPage))
	app.Get("/ai-providers", uiPage(aiProviderHandler.GetSettingsPage))
	app.Get("/settings", uiPage(settingsHandler.GetSettingsPage))
	app.Get("/users", uiAdminPage(userHandler.GetUsersPage))
	app.Get("/orgs", uiAdminPage(orgHandler.GetOrgsPage))
	app.Get("/meetings", uiPage(meetingHandler.GetMeetingsPage))
	app.Get("/trash", uiPage(trashHandler.GetTrashPage))
	// Màn giọng mẫu dưới nhóm Cấu hình: có địa chỉ riêng để mở, F5 và copy URL được.
	app.Get("/voiceprints", uiPage(meetingHandler.GetVoiceprintsPage))
	// ":id" phải đứng SAU các đường dẫn tĩnh ở trên.
	app.Get("/meetings/new", uiPage(meetingHandler.GetNewMeetingForm))
	app.Get("/meetings/:id", uiPage(meetingHandler.GetMeetingDetail))

	app.Static("/", "./public")

	bindAddr := fmt.Sprintf("%s:%d", cfg.ServerHost, cfg.Port)
	log.Printf("Server listening on %s", bindAddr)

	// ── Hồ sơ hiệu năng (pprof) — MẶC ĐỊNH TẮT ──
	// Cổng riêng, không dùng chung router Fiber: nginx không chuyển tiếp cổng này
	// nên không lộ ra ngoài, và không có xác thực nào — vì thế phải nghe trong máy
	// (127.0.0.1) hoặc đi qua `docker compose exec`.
	var pprofSrv *http.Server
	if cfg.PprofAddr != "" {
		mux := http.NewServeMux()
		mux.HandleFunc("/debug/pprof/", pprof.Index)
		mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
		mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
		mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
		mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
		pprofSrv = &http.Server{Addr: cfg.PprofAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		go func() {
			if err := pprofSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				slog.Error("pprof dừng bất thường", "addr", cfg.PprofAddr, "error", err)
			}
		}()
		slog.Warn("ĐÃ BẬT pprof — chỉ dùng khi chẩn đoán, xong thì tắt (PPROF_ADDR=)",
			"addr", cfg.PprofAddr)
	}

	// ── Tắt máy gọn (W05 phần còn lại) ──
	// SIGINT/SIGTERM (docker stop gửi SIGTERM): ngừng nhận việc nền mới, huỷ việc
	// đang chạy theo ctx, chờ hàng đợi tắt trong thời hạn rồi mới đóng HTTP server.
	// Ngân sách dọn 8s, ngắn hơn 10s Docker chờ trước khi SIGKILL, để không bị giết
	// giữa lúc dọn.
	errCh := make(chan error, 1)
	go func() { errCh <- app.Listen(bindAddr) }()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errCh:
		log.Fatalf("Máy chủ dừng: %v", err)
	case sig := <-sigCh:
		log.Printf("Nhận tín hiệu %s — tắt máy gọn...", sig)
	}

	const drainBudget = 8 * time.Second
	drainCtx, drainCancel := context.WithTimeout(context.Background(), drainBudget)
	defer drainCancel()

	cancelWorker() // dừng mọi worker nền và huỷ việc đang chạy
	if err := jobQueue.Stop(drainCtx); err != nil {
		log.Printf("Hàng đợi tác vụ nền chưa tắt kịp: %v", err)
	}
	jobQueue.LogStats()

	if err := app.ShutdownWithContext(drainCtx); err != nil {
		log.Printf("Đóng HTTP server chưa gọn: %v", err)
	}
	if pprofSrv != nil {
		pprofCtx, pprofCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer pprofCancel()
		if err := pprofSrv.Shutdown(pprofCtx); err != nil {
			log.Printf("Đóng cổng pprof chưa gọn: %v", err)
		}
	}
	log.Println("Đã tắt máy chủ.")
}
