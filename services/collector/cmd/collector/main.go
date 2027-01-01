package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/hamadalikhan8770/kubernets/services/collector/contract"
	"github.com/hamadalikhan8770/kubernets/services/collector/internal/delivery"
	"github.com/hamadalikhan8770/kubernets/services/collector/internal/kube"
	"github.com/hamadalikhan8770/kubernets/services/collector/internal/runner"
)

func main() {
	if err := run(); err != nil {
		log.Printf("collector stopped: %v", err)
		os.Exit(1)
	}
}

func run() error {
	kubeConfig, err := kube.ConfigFromEnv()
	if err != nil {
		return err
	}
	kubeClient, err := kube.New(kubeConfig)
	if err != nil {
		return err
	}
	deliveryConfig, err := delivery.ConfigFromEnv()
	if err != nil {
		return err
	}
	deliveryClient, err := delivery.New(deliveryConfig)
	if err != nil {
		return err
	}
	config, err := runnerConfigFromEnv()
	if err != nil {
		return err
	}
	collectorRunner, err := runner.New(kubeClient, deliveryClient, config, func(message string) {
		log.Print(message)
	})
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("collector started with interval=%s", config.Interval)
	if err := collectorRunner.Run(ctx); err != nil {
		return err
	}
	log.Printf("collector shutdown complete")
	return nil
}

func runnerConfigFromEnv() (runner.Config, error) {
	interval, err := durationFromEnv("COLLECTOR_INTERVAL", 5*time.Minute)
	if err != nil || interval < 10*time.Second || interval > 24*time.Hour {
		return runner.Config{}, errors.New("COLLECTOR_INTERVAL must be between 10s and 24h")
	}
	collectionLimit, err := durationFromEnv("COLLECTOR_TIMEOUT", 4*time.Minute)
	if err != nil || collectionLimit < time.Second || collectionLimit > 10*time.Minute {
		return runner.Config{}, errors.New("COLLECTOR_TIMEOUT must be between 1s and 10m")
	}
	attempts := 5
	if value := strings.TrimSpace(os.Getenv("COLLECTOR_RETRY_ATTEMPTS")); value != "" {
		attempts, err = strconv.Atoi(value)
		if err != nil || attempts < 1 || attempts > 8 {
			return runner.Config{}, errors.New("COLLECTOR_RETRY_ATTEMPTS must be between 1 and 8")
		}
	}
	baseDelay, err := durationFromEnv("COLLECTOR_RETRY_BASE_DELAY", time.Second)
	if err != nil || baseDelay < 100*time.Millisecond || baseDelay > time.Minute {
		return runner.Config{}, errors.New("COLLECTOR_RETRY_BASE_DELAY must be between 100ms and 1m")
	}
	maxDelay, err := durationFromEnv("COLLECTOR_RETRY_MAX_DELAY", 30*time.Second)
	if err != nil || maxDelay < baseDelay || maxDelay > 5*time.Minute {
		return runner.Config{}, errors.New("COLLECTOR_RETRY_MAX_DELAY must be at least the base delay and at most 5m")
	}
	version := strings.TrimSpace(os.Getenv("COLLECTOR_VERSION"))
	if version == "" {
		version = "dev"
	}
	if len(version) > contract.MaxCollectorVersion {
		return runner.Config{}, errors.New("COLLECTOR_VERSION exceeds the maximum length")
	}
	return runner.Config{
		Version:         version,
		Interval:        interval,
		CollectionLimit: collectionLimit,
		MaxAttempts:     attempts,
		BaseDelay:       baseDelay,
		MaxDelay:        maxDelay,
	}, nil
}

func durationFromEnv(name string, fallback time.Duration) (time.Duration, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, err
	}
	return duration, nil
}
