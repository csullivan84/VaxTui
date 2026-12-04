package server

import (
	"net/http"

	"shelley.exe.dev/models"
)

// spendReporter is the model manager's daily spend accounting.
type spendReporter interface {
	SpendStatus() models.SpendStatus
	OnSpendChange(func(models.SpendStatus))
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

// dailySpend is today's estimated spend, if the model manager keeps it.
func (s *Server) dailySpend() (models.SpendStatus, bool) {
	r, ok := s.llmManager.(spendReporter)
	if !ok {
		return models.SpendStatus{}, false
	}
	return r.SpendStatus(), true
}

// publishDailySpend streams the current status, as after the limit changes.
func (s *Server) publishDailySpend() {
	if status, ok := s.dailySpend(); ok {
		s.streamPub.Broadcast(StreamResponse{DailySpend: &status})
	}
}

func (s *Server) handleGetDailySpend(w http.ResponseWriter, r *http.Request) {
	status, _ := s.dailySpend()
	writeJSON(w, http.StatusOK, status)
}
