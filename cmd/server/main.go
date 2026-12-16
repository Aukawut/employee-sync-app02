// Command server syncs employees from DB_USER_MIRROR (SQL 2022) to
// DB_ITDATA (SQL 2005) on a schedule and on demand.
//
//	server              run API + daily schedule
//	server -once        run one sync and exit (exit code 1 on failure)
//	server -once -dry-run   compare only, write nothing
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // timezone data inside minimal containers

	"github.com/robfig/cron/v3"

	"employee-sync/internal/api"
	"employee-sync/internal/config"
	"employee-sync/internal/db"
	"employee-sync/internal/mailer"
	"employee-sync/internal/syncer"
)

func main() {
	once := flag.Bool("once", false, "run one sync and exit")
	dryRun := flag.Bool("dry-run", false, "with -once: compare only, write nothing")
	flag.Parse()
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("[employee-sync] ")

	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	loc, err := time.LoadLocation(cfg.TZ)
	if err != nil {
		log.Fatalf("invalid TZ %q: %v", cfg.TZ, err)
	}

	src, err := db.Open(cfg.Source.DSN(), cfg.Source.Schema, cfg.Source.Table)
	if err != nil {
		log.Fatalf("source: %v", err)
	}
	defer src.Close()
	dst, err := db.Open(cfg.Target.DSN(), cfg.Target.Schema, cfg.Target.Table)
	if err != nil {
		log.Fatalf("target: %v", err)
	}
	defer dst.Close()

	s := syncer.New(src, dst, mailer.New(cfg.Mail, loc, cfg.MailOnNoChange), syncer.Options{
		KeyColumn:      cfg.KeyColumn,
		ExcludeColumns: cfg.ExcludeColumns,
	})

	if *once {
		r, _ := s.Run(context.Background(), "cli", *dryRun)
		if !r.OK() {
			os.Exit(1)
		}
		return
	}

	checkConnections(src, dst, cfg)

	c := cron.New(cron.WithLocation(loc))
	nextRun := func() time.Time { return time.Time{} }
	if cfg.Cron != "off" {
		entry, err := c.AddFunc(cfg.Cron, func() {
			if _, err := s.Run(context.Background(), "schedule", false); err != nil {
				log.Printf("scheduled sync skipped: %v", err)
			}
		})
		if err != nil {
			log.Fatalf("invalid SYNC_CRON %q: %v", cfg.Cron, err)
		}
		nextRun = func() time.Time { return c.Entry(entry).Next }
	} else {
		log.Print("SYNC_CRON=off: internal schedule disabled, use POST /api/sync")
	}
	c.Start()

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           api.Handler(s, cfg.APIKey, nextRun),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		log.Printf("listening on %s, schedule %q (%s), next run %s",
			cfg.HTTPAddr, cfg.Cron, cfg.TZ, nextRun().Format("2006-01-02 15:04"))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	log.Print("shutting down")
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second) // compose stop_grace_period is 60s
	defer cancel()
	_ = srv.Shutdown(ctx)
	select { // let a scheduled sync in progress finish
	case <-c.Stop().Done():
	case <-ctx.Done():
	}
}

// checkConnections logs (but does not fail on) unreachable databases.
func checkConnections(src, dst *db.Table, cfg config.Config) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := src.Ping(ctx); err != nil {
		log.Printf("WARNING: source %s/%s unreachable: %v", cfg.Source.Server, cfg.Source.Name, err)
	} else {
		log.Printf("source %s/%s OK", cfg.Source.Server, cfg.Source.Name)
	}
	if err := dst.Ping(ctx); err != nil {
		log.Printf("WARNING: target %s/%s unreachable: %v", cfg.Target.Server, cfg.Target.Name, err)
	} else {
		log.Printf("target %s/%s OK", cfg.Target.Server, cfg.Target.Name)
	}
}
