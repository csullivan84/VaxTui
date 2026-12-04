package db

import (
	"context"
	"database/sql"
	"errors"

	"shelley.exe.dev/db/generated"
)

// ConversationSSHHost is the machine a conversation works on over SSH: host
// is its SSH destination, and HostDir the conversation's working directory
// on this host. Subagents have their root's.
type ConversationSSHHost = generated.ConversationSshHost

// GetConversationSSHHost returns the SSH host conversationID (or its root)
// works on, or nil when it works on this host.
func (db *DB) GetConversationSSHHost(ctx context.Context, conversationID string) (*ConversationSSHHost, error) {
	var host generated.ConversationSshHost
	err := db.Queries(ctx, func(q *generated.Queries) error {
		var err error
		host, err = q.GetConversationSSHHost(ctx, conversationID)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &host, nil
}

// ConversationTree is conversationID and its subagents, at any depth.
func (db *DB) ConversationTree(ctx context.Context, conversationID string) ([]string, error) {
	var ids []string
	err := db.Queries(ctx, func(q *generated.Queries) error {
		var err error
		ids, err = q.ListConversationTree(ctx, conversationID)
		return err
	})
	return ids, err
}

// MoveConversation moves top-level conversation conversationID, with its
// subagents, to dir on host, keeping hostDir as its directory here; host ""
// is this host, where dir is then. All or nothing.
func (db *DB) MoveConversation(ctx context.Context, conversationID, host, hostDir, dir string) error {
	return db.pool.Tx(ctx, func(ctx context.Context, tx *Tx) error {
		q := generated.New(tx.Conn())
		var err error
		if host == "" {
			err = q.DeleteConversationSSHHost(ctx, conversationID)
		} else {
			err = q.SetConversationSSHHost(ctx, generated.SetConversationSSHHostParams{ConversationID: conversationID, Host: host, HostDir: hostDir})
		}
		if err != nil {
			return err
		}
		ids, err := q.ListConversationTree(ctx, conversationID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := q.UpdateConversationCwd(ctx, generated.UpdateConversationCwdParams{Cwd: &dir, ConversationID: id}); err != nil {
				return err
			}
		}
		return nil
	})
}

// sshHosts maps each conversation working on an SSH host, subagents
// included, to it. Listing queries call it in the read transaction that
// lists the conversations.
func sshHosts(ctx context.Context, q *generated.Queries) (map[string]string, error) {
	rows, err := q.ListConversationSSHHosts(ctx)
	if err != nil {
		return nil, err
	}
	hosts := make(map[string]string, len(rows))
	for _, r := range rows {
		hosts[r.ConversationID] = r.Host
	}
	return hosts, nil
}
