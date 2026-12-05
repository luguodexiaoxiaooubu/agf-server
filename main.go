package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"server/config"
)

func init() {
	config.InitServerTimezone()
}

func main() {
	if err := run(); err != nil {
		log.Printf("%v", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return RunServer(ctx, RunOptions{
		FreezeStoreOnShutdown: true,
	})
}
