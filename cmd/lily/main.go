// Command lily is the single application entry point: it parses flags and
// delegates to the bootstrap composition root.
package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/lynvael/Lily/internal/bootstrap"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)

	err := bootstrap.Run(ctx)
	stop()
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("lily: %v", err)
		os.Exit(1)
	}
}
