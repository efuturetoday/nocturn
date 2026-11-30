package main

import (
	"fmt"
	"net/http"
	"os"
	"time"
)

// cmdHealth asks a running daemon whether it serves (GET /healthz) and answers with the exit code:
// 0 when it does, 1 when it does not or cannot be reached. It exists for a container's health check,
// which in an image without a shell has no curl to call.
func cmdHealth(addr string) int {
	res, err := (&http.Client{Timeout: 5 * time.Second}).Get(httpBase(addr) + "/healthz")
	if err != nil {
		fmt.Fprintf(os.Stderr, "health: cannot reach the daemon at %s: %v\n", addr, err)
		return 1
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		fmt.Fprintf(os.Stderr, "health: the daemon at %s answered %s\n", addr, res.Status)
		return 1
	}
	return 0
}
