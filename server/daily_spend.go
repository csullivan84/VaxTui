package server

import (
	"context"
	"net/http"

	"shelley.exe.dev/models"
)

// spendReporter is the model manager's daily spend accounting.
type spendReporter interface {
	SpendStatus() (models.SpendStatus, error)
	OnSpendChange(func(models.SpendStatus))
}

// spendChecker refuses a model call made outside the model manager, as the
// manager refuses its own.
type spendChecker interface {
	CheckSpend(context.Context) error
}

// checkSpend is nil unless the model manager keeps a daily spend limit that
// refuses new calls now (reached, or unreadable).
func (s *Server) checkSpend(ctx context.Context) error {
	if c, ok := s.llmManager.(spendChecker); ok {
		return c.CheckSpend(ctx)
	}
	return nil
}

// watchDailySpend streams each change to the day's spend while a limit is set,
// so every page can warn as the limit nears.
func (s *Server) watchDailySpend() {
	if r, ok := s.llmManager.(spendReporter); ok {
		r.OnSpendChange(func(status models.SpendStatus) {
			if status.LimitUSD > 0 {
				s.streamPub.Broadcast(StreamResponse{DailySpend: &status})
			}
		})
	}
}

// dailySpend is today's estimated spend, if the model manager keeps it and
// it can be read.
func (s *Server) dailySpend() (models.SpendStatus, bool) {
	r, ok := s.llmManager.(spendReporter)
	if !ok {
		return models.SpendStatus{}, false
	}
	status, err := r.SpendStatus()
	if err != nil {
		s.logger.Error("Failed to read the daily spend", "error", err)
		return models.SpendStatus{}, false
	}
	return status, true
}

// publishDailySpend streams the current status, as after the limit changes.
func (s *Server) publishDailySpend() {
	if status, ok := s.dailySpend(); ok {
		s.streamPub.Broadcast(StreamResponse{DailySpend: &status})
	}
}

func (s *Server) handleGetDailySpend(w http.ResponseWriter, r *http.Request) {
	reporter, ok := s.llmManager.(spendReporter)
	if !ok {
		writeJSON(w, http.StatusOK, models.SpendStatus{})
		return
	}
	status, err := reporter.SpendStatus()
	if err != nil {
		s.internalError(w, "Read the daily spend", err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}
