package routes

import (
	"context"
	"log"
	"time"

	"github.com/Trycatch-tv/tryckers-backend/src/internal/api/handlers"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/api/middlewares"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/config"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/enums"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/repository"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/services"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/services/email"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/services/storage"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func SetupV1(r *gin.Engine, db *gorm.DB) {
	cfg := config.Load()
	storageService, err := storage.NewStorageFromConfig(context.Background(), cfg)
	if err != nil {
		log.Fatalf("Failed to initialize storage service: %v", err)
	}
	log.Printf("Storage initialized: driver=%s bucket=%s mediaBaseURL=%s", cfg.StorageDriver, cfg.S3Bucket, cfg.MediaPublicBaseURL)

	emailSender, err := email.NewEmailSenderFromConfig(context.Background(), cfg)
	if err != nil {
		log.Fatalf("Failed to initialize email service: %v", err)
	}
	log.Printf("Email service initialized: provider=%s from=%s", cfg.EmailProvider, cfg.EmailFrom)

	userRepo := &repository.UserRepository{DB: db}
	userService := &services.UserService{Repo: userRepo, Storage: storageService}
	userHandler := &handlers.UserHandler{Service: userService}
	passwordResetRepo := &repository.PasswordResetRepository{DB: db}
	passwordResetService := &services.PasswordResetService{
		Repo:         passwordResetRepo,
		EmailSender:  emailSender,
		AppPublicURL: cfg.AppPublicURL,
		TTLMinutes:   cfg.PasswordResetTTLMinutes,
	}
	passwordResetHandler := &handlers.PasswordResetHandler{Service: passwordResetService}
	forgotLimiter := middlewares.NewSlidingWindowRateLimiter(5, 15*time.Minute)
	resetLimiter := middlewares.NewSlidingWindowRateLimiter(10, 15*time.Minute)

	passwordChangeLookup := func(userID uuid.UUID) (*time.Time, error) {
		user, findErr := userRepo.FindByID(userID)
		if findErr != nil {
			return nil, findErr
		}
		return user.PasswordChangedAt, nil
	}

	postRepo := &repository.PostRepository{DB: db}
	postService := &services.PostService{Repo: postRepo, Storage: storageService}
	postHandler := &handlers.PostHandler{Service: postService}
	commentRepo := &repository.CommentRepository{DB: db}
	commentService := &services.CommentService{Repo: commentRepo}
	commentHandler := &handlers.CommentHandler{Service: commentService, PostService: postService}
	mediaHandler := &handlers.MediaHandler{Storage: storageService}

	// Entrega controlada de archivos multimedia (usado en Dev con S3 Dev sin CloudFront)
	r.GET("/media/*key", mediaHandler.GetMedia)
	api := r.Group("/api/v1")
	{
		// Health check
		r.GET("/health", func(c *gin.Context) {
			c.JSON(200, gin.H{
				"status":  "healthy",
				"service": "tryckers-backend",
			})
		})
		api.GET("/health", func(c *gin.Context) {
			c.JSON(200, gin.H{
				"status":  "healthy",
				"service": "tryckers-backend",
			})
		})

		// Rutas públicas (no requieren autenticación)
		api.POST("/register", userHandler.CreateUser)
		api.POST("/login", userHandler.Login)
		api.POST("/refresh-token", userHandler.RefreshToken)
		api.POST("/auth/forgot-password", middlewares.RateLimitMiddleware(forgotLimiter), passwordResetHandler.ForgotPassword)
		api.POST("/auth/reset-password", middlewares.RateLimitMiddleware(resetLimiter), passwordResetHandler.ResetPassword)

		// Rutas protegidas (requieren autenticación)
		protected := api.Group("/")
		protected.Use(middlewares.AuthMiddleware(passwordChangeLookup))
		{
			// Users
			protected.GET("/users", middlewares.RoleMiddleware(enums.Admin, enums.Member), userHandler.GetAll)
			protected.GET("/perfil/:username", userHandler.Perfil)
			protected.PUT("/users/me", userHandler.UpdateMe)
			protected.PUT("/perfil", userHandler.UpdateMe)
			protected.POST("/users/me/avatar", userHandler.UploadAvatar)
			protected.POST("/users/me/banner", userHandler.UploadBanner)
			protected.DELETE("/users/me/avatar", userHandler.DeleteAvatar)
			protected.DELETE("/users/me/banner", userHandler.DeleteBanner)

			// Posts
			protected.POST("/posts", postHandler.CreatePost)
			protected.POST("/posts/image", postHandler.UploadPostImage)
			protected.GET("/posts", postHandler.GetAllPosts)
			protected.GET("/cartelera", postHandler.Cartelera)
			protected.GET("/posts/:id", postHandler.GetPostById)
			protected.PUT("/posts", postHandler.UpdatePost)
			protected.DELETE("/posts/:id", postHandler.DeletePost)
			protected.POST("/posts/:id/vote", postHandler.PostVote)
			protected.GET("/users/:ownerId/posts", postHandler.GetPostsByUserId)

			// Comments
			protected.POST("/comments", commentHandler.CreateComment)
			protected.GET("/posts/:id/comments", commentHandler.GetCommentsByPostId)
			protected.PUT("/comments/:id", commentHandler.UpdateComment)
			protected.DELETE("/comments/:id", commentHandler.DeleteComment)
		}
	}
}
