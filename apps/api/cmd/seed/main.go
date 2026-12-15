// Package main runs the Qafia synthetic data seeder CLI.
package main

import (
	"log/slog"
	"os"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	// shortcut: synthetic 100k-poem seeder implemented in M2.
	logger.Info("seed implemented in M2")
}
