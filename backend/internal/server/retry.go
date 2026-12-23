package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/lokistars/lucky-ai/backend/internal/provider"
)

func (s *Server) retryLoop(ctx context.Context, fn func(try int, canRetry bool) (retry bool, err error)) error {
	retries := s.cfg.Upstream.Retries()
	for try := 0; ; try++ {
		retry, err := fn(try, try < retries)
		if !retry || try >= retries {
			return err
		}

		recordRetry(ctx)
		timer := time.NewTimer(s.cfg.Upstream.RetryBackoff() << try)
		select {
		case <-ctx.Done():
			timer.Stop()
			return err
		case <-timer.C:
		}
	}
}

func retryableStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	}
	return false
}

func retryableErr(err error) bool {
	var ue *provider.UpstreamError
	if !errors.As(err, &ue) {
		return false
	}
	return retryableStatus(ue.Status)
}
