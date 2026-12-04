// Where a conversation works, in words: "build-box in /home/dev/project", or
// "this host in /Users/me/x". Spoken after a move and shown in the move dialog.
export function machineWhere(sshHost: string | undefined, cwd: string): string {
  return `${sshHost || "this host"} in ${cwd}`;
}

// Why a view of this host's files is not offered for a conversation on an
// SSH host: it would show this host's directory, not the conversation's.
export function remoteViewRefusal(view: string, sshHost: string): string {
  return `${view} shows this host only; this conversation works on ${sshHost}.`;
}
