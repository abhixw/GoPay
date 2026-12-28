package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"
)

// healthcheck asks the server in this container whether it is ready. Docker
// runs it as "server healthcheck", because the image has no curl or shell.
func healthcheck(ctx context.Context) error {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	ctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/ready", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("server is not ready: %s", resp.Status)
	}
	return nil
}
