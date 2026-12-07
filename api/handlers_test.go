package api

import (
	"log"
	"os"
)

func newTestHandlers() *Handlers {
	return &Handlers{
		logger: log.New(os.Stderr, "[test] ", 0),
	}
}
