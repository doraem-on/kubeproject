// Command kubeproject scans real container images across AWS ECR, Azure
// ACR, and GCP Artifact Registry using kubescape's pkg/imagescan cloud
// adaptors, aggregates the results, and serves them over a small dashboard.
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/doraem-on/kubeproject/internal/api"
	"github.com/doraem-on/kubeproject/internal/clusterwatcher"
	"github.com/doraem-on/kubeproject/internal/config"
	"github.com/doraem-on/kubeproject/internal/scanner"
	"github.com/doraem-on/kubeproject/internal/store"
)

func main() {
	configPath := flag.String("config", "config.yaml", "path to config.yaml")
	webRoot := flag.String("web", "web", "path to static dashboard assets")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("loading config: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st := store.New()

	runScanCycle := func() {
		targets := cfg.Targets

		if cfg.ClusterWatch.Enabled {
			w, err := clusterwatcher.New(cfg.ClusterWatch.KubeContext, cfg.ClusterWatch.Namespace)
			if err != nil {
				log.Printf("cluster watcher init failed: %v", err)
			} else {
				discovered, err := w.DiscoverTargets(ctx)
				if err != nil {
					log.Printf("cluster discovery failed: %v", err)
				} else {
					log.Printf("cluster watch discovered %d target(s)", len(discovered))
					targets = append(targets, discovered...)
				}
			}
		}

		if len(targets) == 0 {
			log.Printf("no scan targets configured or discovered this cycle")
			return
		}

		results, errs := scanner.ScanAll(ctx, targets)
		for _, e := range errs {
			log.Printf("scan error: %v", e)
		}
		log.Printf("scanned %d image(s) across %d target(s), %d error(s)", len(results), len(targets), len(errs))
		st.Put(results, errs)
	}

	// Scan once immediately at startup.
	runScanCycle()

	if cfg.ScanInterval != "" {
		interval, err := time.ParseDuration(cfg.ScanInterval)
		if err != nil {
			log.Fatalf("invalid scanInterval %q: %v", cfg.ScanInterval, err)
		}
		go func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					runScanCycle()
				}
			}
		}()
	}

	srv := &http.Server{
		Addr:    cfg.ListenAddr,
		Handler: api.New(st, *webRoot).Handler(),
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	log.Printf("kubeproject listening on %s", cfg.ListenAddr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}
