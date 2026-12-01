// Command mate-literario-server runs the Mate Literario book club API.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
	"github.com/joacoague15/mate-literario-server/internal/attendance"
	"github.com/joacoague15/mate-literario-server/internal/book"
	"github.com/joacoague15/mate-literario-server/internal/bookfile"
	"github.com/joacoague15/mate-literario-server/internal/comment"
	"github.com/joacoague15/mate-literario-server/internal/config"
	"github.com/joacoague15/mate-literario-server/internal/database"
	"github.com/joacoague15/mate-literario-server/internal/library"
	"github.com/joacoague15/mate-literario-server/internal/meeting"
	"github.com/joacoague15/mate-literario-server/internal/profile"
	"github.com/joacoague15/mate-literario-server/internal/proposal"
	"github.com/joacoague15/mate-literario-server/internal/rating"
	"github.com/joacoague15/mate-literario-server/internal/reading"
	"github.com/joacoague15/mate-literario-server/internal/server"
	"github.com/joacoague15/mate-literario-server/internal/supabase"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server exited with error", "error", err.Error())
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	applied, err := database.Migrate(ctx, pool)
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		logger.Info("migrations up to date")
	} else {
		logger.Info("migrations applied", "versions", applied)
	}

	accounts := account.NewHandler(account.NewService(account.NewStore(pool)), logger)
	books := book.NewHandler(book.NewService(book.NewStore(pool)), logger, accounts.RequireAuth)
	proposals := proposal.NewHandler(proposal.NewService(proposal.NewStore(pool)), logger, accounts.RequireAuth)
	readings := reading.NewHandler(reading.NewService(reading.NewStore(pool)), logger, accounts.RequireAuth)
	libraries := library.NewHandler(library.NewService(library.NewStore(pool)), logger, accounts.RequireAuth)
	meetings := meeting.NewHandler(meeting.NewService(meeting.NewStore(pool)), logger, accounts.RequireAuth)
	attendances := attendance.NewHandler(attendance.NewService(attendance.NewStore(pool)), logger, accounts.RequireAuth)
	profiles := profile.NewHandler(profile.NewService(profile.NewStore(pool)), logger, accounts.RequireAuth)
	comments := comment.NewHandler(comment.NewService(comment.NewStore(pool)), logger, accounts.RequireAuth)
	ratings := rating.NewHandler(rating.NewService(rating.NewStore(pool)), logger, accounts.RequireAuth)
	storage := supabase.New(cfg.SupabaseURL, cfg.SupabaseServiceKey, cfg.SupabaseBucket)
	bookFiles := bookfile.NewHandler(bookfile.NewService(bookfile.NewStore(pool), storage, time.Now), logger, accounts.RequireAuth)

	register := func(mux *http.ServeMux) {
		accounts.Register(mux)
		books.Register(mux)
		proposals.Register(mux)
		readings.Register(mux)
		libraries.Register(mux)
		meetings.Register(mux)
		attendances.Register(mux)
		profiles.Register(mux)
		comments.Register(mux)
		ratings.Register(mux)
		bookFiles.Register(mux)
	}
	logger.Info("cors allowed origins", "origins", cfg.CORSAllowedOrigins)
	return server.New(cfg.Port, logger, pool, cfg.CORSAllowedOrigins, register).Run(ctx)
}
