package server

import (
	"context"
	"net/http"

	"shelley.exe.dev/models"
)

// backgroundModel is the background_model setting when it names an available
// model, or "" for automatic.
func (s *Server) backgroundModel(ctx context.Context) string {
	modelID, err := s.db.GetSetting(ctx, models.BackgroundModelSettingKey)
	if err != nil || modelID == "" || !s.llmManager.HasModel(modelID) {
		return ""
	}
	return modelID
}

// goalReviewerModel is the model a goal check runs on: the background model
// when one is set, else the conversation's own model.
func (s *Server) goalReviewerModel(ctx context.Context, conversationModelID string) string {
	if modelID := s.backgroundModel(ctx); modelID != "" {
		return modelID
	}
	return conversationModelID
}

// modelName is a model's display name, or its id.
func (s *Server) modelName(modelID string) string {
	if info := s.llmManager.GetModelInfo(modelID); info != nil && info.DisplayName != "" {
		return info.DisplayName
	}
	return modelID
}

type backgroundModelResponse struct {
	// Model is the background_model setting, "" for automatic.
	Model            string `json:"model"`
	ModelDisplayName string `json:"model_display_name,omitempty"`
	// Automatic is the workhorse picked for the given conversation model when
	// the setting is empty.
	Automatic            string `json:"automatic"`
	AutomaticDisplayName string `json:"automatic_display_name"`
}

// handleGetBackgroundModel reports the background_model setting and what
// automatic resolves to for ?model= (the server's default model if absent).
func (s *Server) handleGetBackgroundModel(w http.ResponseWriter, r *http.Request) {
	conversationModel := r.URL.Query().Get("model")
	if conversationModel == "" || !s.llmManager.HasModel(conversationModel) {
		conversationModel = s.effectiveDefaultModel(s.getModelList())
	}
	automatic := conversationModel
	if chooser, ok := s.llmManager.(interface{ AutomaticWorkhorseModelID(string) string }); ok {
		automatic = chooser.AutomaticWorkhorseModelID(conversationModel)
	}
	resp := backgroundModelResponse{
		Model:                s.backgroundModel(r.Context()),
		Automatic:            automatic,
		AutomaticDisplayName: s.modelName(automatic),
	}
	if resp.Model != "" {
		resp.ModelDisplayName = s.modelName(resp.Model)
	}
	writeJSON(w, http.StatusOK, resp)
}
