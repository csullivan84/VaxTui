package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"shelley.exe.dev/db"
	"shelley.exe.dev/db/generated"
	"shelley.exe.dev/llm"
)

// moveConversationRequest is the body of PUT /api/conversation/ID/machine:
// where the conversation's tools work from its next turn. Host is an SSH
// destination ([user@]host or a ~/.ssh/config alias), or "" for this host;
// Dir is the working directory there. On this host, Dir defaults to the
// directory the conversation had here before it moved.
type moveConversationRequest struct {
	Host string `json:"host"`
	Dir  string `json:"dir"`
}

// errMoveRefused marks a move the request itself can't make (409).
var errMoveRefused = errors.New("move refused")

// handleMoveConversation moves an idle top-level conversation, with its
// subagents, to an SSH host or back to this host. Upstream's equivalent is
// PUT /api/conversation/ID/vm (4c255562), limited here to SSH hosts.
func (s *Server) handleMoveConversation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req moveConversationRequest
	if !decodeStrict(w, r, &req) {
		return
	}
	ctx := r.Context()
	conversation, err := s.db.GetConversationByID(ctx, id)
	if err != nil {
		http.Error(w, "Conversation not found", http.StatusNotFound)
		return
	}
	switch {
	case conversation.ParentConversationID != nil:
		http.Error(w, "a subagent works on its conversation's machine", http.StatusConflict)
		return
	case conversation.Archived:
		http.Error(w, "the conversation is archived", http.StatusConflict)
		return
	case conversation.IsDraft:
		http.Error(w, "the conversation is still a draft; send its first message, then move it", http.StatusConflict)
		return
	}
	current, err := s.db.GetConversationSSHHost(ctx, id)
	if err != nil {
		s.internalError(w, "Failed to load the conversation's machine", err, "conversationID", id)
		return
	}
	dir, hostDir, err := s.moveDestination(ctx, conversation, current, req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	userEmail := r.Header.Get("X-ExeDev-Email")
	manager, err := s.getOrCreateConversationManager(contextWithUserEmail(ctx, userEmail), id, userEmail)
	if err != nil {
		s.internalError(w, "Failed to get conversation manager for a move", err, "conversationID", id)
		return
	}
	tree, err := s.db.ConversationTree(ctx, id)
	if err != nil {
		s.internalError(w, "Failed to list the conversation's subagents", err, "conversationID", id)
		return
	}
	// The loop's tools are built for its machine: the conversation's loops,
	// its subagents' included, are rebuilt at their next turn.
	err = manager.resetLoopAfter(true, func() error {
		for _, cid := range tree {
			if s.IsAgentWorking(cid) {
				return fmt.Errorf("%w: finish or stop the current turn, and its subagents', to move the conversation", errMoveRefused)
			}
		}
		return s.db.MoveConversation(ctx, id, req.Host, hostDir, dir)
	})
	if errors.Is(err, errMoveRefused) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		s.internalError(w, "Failed to move the conversation", err, "conversationID", id)
		return
	}
	for _, cid := range tree[1:] {
		s.mu.Lock()
		sub := s.activeConversations[cid]
		s.mu.Unlock()
		if sub != nil {
			sub.resetLoop(true)
		}
	}
	// The move has happened: a failed notice must not read as a failed move.
	if err := s.recordMachineChangeNotice(ctx, manager, derefString(conversation.Cwd), dir, req.Host); err != nil {
		s.logger.Error("Conversation moved, but the agent was not told", "conversationID", id, "error", err)
	}
	updated, err := s.db.GetConversationByID(ctx, id)
	if err != nil {
		s.internalError(w, "Failed to reload the moved conversation", err, "conversationID", id)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversation": updated, "ssh_host": req.Host})
}

// moveDestination validates a move and returns the conversation's working
// directory after it, and its directory on this host while it is on an SSH
// host. A directory here must exist; one on an SSH host is checked there,
// which also proves the host can be reached.
func (s *Server) moveDestination(ctx context.Context, conversation *generated.Conversation, current *db.ConversationSSHHost, req moveConversationRequest) (dir, hostDir string, err error) {
	if req.Dir != "" {
		if !filepath.IsAbs(req.Dir) {
			return "", "", fmt.Errorf("the directory must be an absolute path")
		}
		dir = filepath.Clean(req.Dir)
	}
	if req.Host == "" {
		switch {
		case dir != "":
		case current != nil:
			dir = current.HostDir
		default:
			dir = derefString(conversation.Cwd)
		}
		return dir, "", validateLocalDir(dir)
	}
	if err := validateSSHHost(req.Host); err != nil {
		return "", "", err
	}
	if dir == "" {
		return "", "", fmt.Errorf("a directory on %s is required", req.Host)
	}
	// The directory here stays the one it had before its first move.
	if current != nil {
		hostDir = current.HostDir
	} else {
		hostDir = derefString(conversation.Cwd)
		if validateLocalDir(hostDir) != nil {
			if hostDir, err = os.UserHomeDir(); err != nil {
				return "", "", err
			}
		}
	}
	return dir, hostDir, s.checkSSHHostDir(ctx, req.Host, dir)
}

func validateLocalDir(dir string) error {
	if dir == "" {
		return fmt.Errorf("a directory is required")
	}
	info, err := os.Stat(dir)
	switch {
	case os.IsNotExist(err):
		return fmt.Errorf("this host has no directory %s", dir)
	case err != nil:
		return fmt.Errorf("cannot use directory %s: %w", dir, err)
	case !info.IsDir():
		return fmt.Errorf("%s is not a directory", dir)
	}
	return nil
}

// recordMachineChangeNotice tells the agent its conversation moved, as a
// working directory change notice (see recordCwdChangeNotice) naming the
// machine. The next loop reads it from the database.
func (s *Server) recordMachineChangeNotice(ctx context.Context, cm *ConversationManager, from, to, host string) error {
	machine := host
	text := fmt.Sprintf("[The user moved this conversation's work to %s, in %s. The ssh_host section of the system prompt describes it.]", host, to)
	if host == "" {
		machine = "this host"
		text = fmt.Sprintf("[The user moved this conversation's work to this Shelley host, in %s. Tools run here again, without ssh_target.]", to)
	}
	created, err := s.db.CreateMessage(ctx, db.CreateMessageParams{
		ConversationID: cm.conversationID,
		Type:           db.MessageTypeUser,
		LLMData:        llm.Message{Role: llm.MessageRoleUser, Content: []llm.Content{{Type: llm.ContentTypeText, Text: text}}},
		UserData:       map[string]any{"cwd_change": true, "from": from, "to": to, "machine": machine},
		UsageData:      llm.Usage{},
	})
	if err != nil {
		return err
	}
	cm.Touch()
	conversation, err := s.db.GetConversationByID(ctx, cm.conversationID)
	if err != nil {
		return err
	}
	cm.publishStream(created.SequenceID, StreamResponse{
		Messages:     toAPIMessages([]generated.Message{*created}),
		Conversation: conversation,
	})
	return nil
}
