// Command rategate runs the RateGate API gateway.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/NewHorizonIT/rategate/internal/config"
	"github.com/NewHorizonIT/rategate/internal/observability"
)

func main() {
	configPath := flag.String("config", "", "path to the YAML config file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid configuration:\n%v\n", err)
		os.Exit(1)
	}

	logger, err := observability.NewLogger(os.Stdout, cfg.Log.Level)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	logger.Info("configuration loaded", "config", cfg)
}
