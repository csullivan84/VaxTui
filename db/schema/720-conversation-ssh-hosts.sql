-- A conversation working on another machine over SSH (VaxTui; upstream keeps
-- its machines in conversation_vms, with exe.dev VMs and projects). host is
-- the SSH destination, [user@]HOST or a ~/.ssh/config alias; the
-- conversation's cwd is then a directory there, and host_dir is its working
-- directory on this host, for tools that only work here. Only top-level
-- conversations have a row: subagents work on their root's machine.
CREATE TABLE conversation_ssh_hosts (
    conversation_id TEXT PRIMARY KEY REFERENCES conversations(conversation_id) ON DELETE CASCADE,
    host TEXT NOT NULL,
    host_dir TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
