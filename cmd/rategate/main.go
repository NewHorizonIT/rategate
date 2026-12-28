// Command rategate runs the RateGate API gateway.
package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"

	"github.com/NewHorizonIT/rategate/internal/config"
)

func main() {
	configPath := flag.String("config", "", "path to the YAML config file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid configuration:\n%v\n", err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	logger.Info("configuration loaded", "config", cfg)
}
