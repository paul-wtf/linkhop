package main

import (
	"fmt"
	"os"

	"github.com/paul-wtf/linkhop/backend-go/internal/logging"
)

func main() {
	logger, err := logging.New(os.Stdout, os.Getenv("LINKHOP_LOG_LEVEL"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	logger.Info("linkhop starting")
}
