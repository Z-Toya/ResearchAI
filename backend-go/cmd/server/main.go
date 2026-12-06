package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"researchai/internal/config"
	"researchai/internal/handler"
	"researchai/internal/model"
	"researchai/internal/service"
	"researchai/internal/worker"
	"syscall"
	"time"
)

func main() {
	c, e := config.Load()
	if e != nil {
		log.Fatal(e)
	}
	db, e := model.Open(c.Database.Driver, c.Database.SQLite, c.Database.DSN)
	if e != nil {
		log.Fatal(e)
	}
	if !model.Ready(db) {
		log.Fatal("run make migrate before starting")
	}
	if e = os.MkdirAll(c.Server.Upload, 0700); e != nil {
		log.Fatal(e)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	reap := func() {
		before := time.Now().UTC().Add(-time.Duration(c.Router.Budget+5) * time.Second).Format(time.RFC3339Nano)
		if err := db.Table("qa_messages").Where("status='running' AND started_at < ?", before).Update("status", "cancelled").Error; err != nil {
			log.Print("unable to recover stale messages")
		}
	}
	reap()
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				reap()
			}
		}
	}()
	api := handler.New(db, c)
	var workerRAG service.PaperService = api.RAG
	if c.Profile != "production" {
		fallbackRAG := service.NewLocalFallbackRAG(api.RAG, api.Library)
		workerRAG = fallbackRAG
		api.Search.Backend = fallbackRAG
		if api.PaperSvc != nil {
			api.PaperSvc.Papers = fallbackRAG
		}
		// Recover any paper previously stuck in failed state due to local rag-python being offline.
		_ = db.Model(&model.Paper{}).
			Where("parse_status = 'failed' AND (last_error LIKE '%connection refused%' OR last_error LIKE '%dial tcp%' OR last_error LIKE '%暂未启动%')").
			Updates(map[string]any{"parse_status": "pending", "lease_until": nil, "last_error": ""}).Error
	}
	jobs := worker.New(db, workerRAG, api.Library, time.Duration(c.RAG.Timeout)*time.Second)
	go jobs.Run(ctx)
	srv := &http.Server{Addr: fmt.Sprintf("%s:%d", c.Server.Bind, c.Server.Port), Handler: api.Routes(), ReadHeaderTimeout: 8 * time.Second, IdleTimeout: 70 * time.Second}
	go func() {
		<-ctx.Done()
		timeout, end := context.WithTimeout(context.Background(), 8*time.Second)
		defer end()
		_ = srv.Shutdown(timeout)
	}()
	if e = srv.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
		log.Fatal(e)
	}
}
