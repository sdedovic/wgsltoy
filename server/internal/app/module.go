package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"time"

	"go.uber.org/fx"
	"go.uber.org/fx/fxevent"
	"go.uber.org/zap"

	"github.com/sdedovic/wgsltoy/internal/controllers"
	"github.com/sdedovic/wgsltoy/internal/domain"
	"github.com/sdedovic/wgsltoy/internal/mail"
	"github.com/sdedovic/wgsltoy/internal/persistence"
	"github.com/sdedovic/wgsltoy/internal/security"
	"github.com/sdedovic/wgsltoy/internal/server"
	"github.com/sdedovic/wgsltoy/internal/views"
)

var Module = fx.Options(
	fx.WithLogger(func(log *zap.Logger) fxevent.Logger {
		return &fxevent.ZapLogger{Logger: log}
	}),

	fx.Provide(
		NewConfig,
		newLogger,

		newPgClient,
		persistence.NewTxManager,
		persistence.NewUserRepository,
		persistence.NewShaderRepository,
		persistence.NewAuthRepository,
		persistence.NewSessionRepository,
		persistence.NewVerificationTokenRepository,
		fx.Annotate(security.NewArgon2Hasher, fx.As(new(domain.PasswordHasher))),
		domain.NewAuthService,
		server.NewAuthMiddleware,

		newInviteCode,
		newMailer,
		newVerificationLink,
		domain.NewVerificationService,
		domain.NewUserService,
		domain.NewShaderService,

		newVite,
		newTemplates,

		controller(controllers.NewHealthController),
		controller(controllers.NewAuthController),
		controller(controllers.NewUserController),
		controller(controllers.NewShaderController),
		controller(newStaticController),
		fx.Annotate(server.NewHandler, fx.ParamTags(``, ``, `group:"controllers"`)),
		newHTTPServer,
	),

	fx.Invoke(func(*http.Server) {}),
	fx.Invoke(startVerificationCleanup),
)

// Controllers are collected as a group, so server doesn't need to import controllers.
func controller(constructor any) any {
	return fx.Annotate(constructor, fx.As(new(server.Controller)), fx.ResultTags(`group:"controllers"`))
}

func newPgClient(lc fx.Lifecycle, config Config) (persistence.PgClient, error) {
	return persistence.NewPgClient(lc, config.DatabaseURL)
}

func newInviteCode(config Config) domain.InviteCode {
	return domain.InviteCode(config.InviteCode)
}

func newMailer(config Config, log *zap.Logger) (domain.Mailer, error) {
	tmpl, err := mail.NewTemplates(filepath.Join(config.TemplateDir, "mail"), config.SiteURL)
	if err != nil {
		return nil, err
	}
	if config.MailProvider == "ses" {
		return mail.NewSESMailer(context.Background(), config.MailFrom, tmpl)
	}
	return mail.NewLogMailer(tmpl, log), nil
}

func newVerificationLink(config Config) domain.VerificationLink {
	return controllers.VerificationLink(config.SiteURL)
}

// startVerificationCleanup deletes stale verification tokens once an hour, while the app runs.
func startVerificationCleanup(lc fx.Lifecycle, verifications domain.VerificationService, log *zap.Logger) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	cleanup := func() {
		if err := verifications.DeleteStale(ctx); err != nil && ctx.Err() == nil {
			log.Error("failed deleting stale verification tokens", zap.Error(err))
		}
	}

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() {
				defer close(done)
				ticker := time.NewTicker(time.Hour)
				defer ticker.Stop()
				for {
					cleanup()
					select {
					case <-ctx.Done():
						return
					case <-ticker.C:
					}
				}
			}()
			return nil
		},
		OnStop: func(stopCtx context.Context) error {
			cancel()
			select {
			case <-done:
				return nil
			case <-stopCtx.Done():
				return stopCtx.Err()
			}
		},
	})
}

func newVite(config Config) (*views.Vite, error) {
	if config.ViteURL != "" {
		return views.NewDevVite(config.ViteURL), nil
	}
	return views.NewVite(config.StaticDir)
}

func newTemplates(config Config, vite *views.Vite) (*views.Templates, error) {
	return views.NewTemplates(config.TemplateDir, vite, controllers.URLFuncs(), config.Dev)
}

func newStaticController(config Config) *controllers.StaticController {
	return controllers.NewStaticController(config.StaticDir)
}

func newHTTPServer(lc fx.Lifecycle, config Config, log *zap.Logger, handler http.Handler) *http.Server {
	srv := server.New(config.Addr, handler)

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			listener, err := net.Listen("tcp", srv.Addr)
			if err != nil {
				return err
			}

			log.Info("starting server", zap.String("addr", srv.Addr))
			go func() {
				if err := srv.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
					log.Error("server stopped", zap.Error(err))
				}
			}()
			return nil
		},
		OnStop: srv.Shutdown,
	})
	return srv
}
