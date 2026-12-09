// Package client implements the experimental Shelley CLI client.
// It communicates with a running Shelley server over a Unix socket or HTTP.
package client

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"shelley.exe.dev/client/socketpath"
)

// defaultClientURL is the socket of the Shelley server running this command
// ($SHELLEY_SOCKET), else the default socket.
func defaultClientURL() string {
	return "unix://" + cmp.Or(os.Getenv("SHELLEY_SOCKET"), socketpath.Default())
}

func parseClientURL(rawURL string) (scheme, address string, err error) {
	if sockPath, ok := strings.CutPrefix(rawURL, "unix://"); ok {
		if sockPath == "" {
			return "", "", fmt.Errorf("unix:// URL must include a socket path")
		}
		return "unix", sockPath, nil
	}
	if strings.HasPrefix(rawURL, "http://") || strings.HasPrefix(rawURL, "https://") {
		return strings.SplitN(rawURL, "://", 2)[0], rawURL, nil
	}
	return "", "", fmt.Errorf("unsupported URL scheme: %s (use unix://, http://, or https://)", rawURL)
}

type multiFlag []string

func (f *multiFlag) String() string { return strings.Join(*f, ", ") }

func (f *multiFlag) Set(value string) error {
	*f = append(*f, value)
	return nil
}

type clientConfig struct {
	serverURL string
	headers   map[string]string
}

func (cc *clientConfig) newHTTPClient() (*http.Client, string, error) {
	scheme, address, err := parseClientURL(cc.serverURL)
	if err != nil {
		return nil, "", err
	}

	switch scheme {
	case "unix":
		transport := &http.Transport{
			DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
				return net.Dial("unix", address)
			},
		}
		return &http.Client{Transport: transport}, "http://localhost", nil
	case "http", "https":
		return &http.Client{}, address, nil
	default:
		return nil, "", fmt.Errorf("unsupported scheme: %s", scheme)
	}
}

func (cc *clientConfig) newRequest(method, url string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return nil, err
	}
	if method == http.MethodPost {
		req.Header.Set("X-Shelley-Request", "1")
	}
	for k, v := range cc.headers {
		req.Header.Set(k, v)
	}
	return req, nil
}

// doJSON sends body, if non-nil, as JSON and decodes a 2xx response into
// out, if non-nil. Other statuses become httpResponseError errors.
func (cc *clientConfig) doJSON(client *http.Client, method, url string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := cc.newRequest(method, url, r)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return httpResponseError(resp)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// streamConversation calls handle with each event of the conversation's
// stream until handle returns true or the stream ends.
func streamConversation(cc *clientConfig, client *http.Client, baseURL, conversationID string, handle func(streamResponseWire) bool) error {
	return streamConversationURL(cc, client, baseURL+"/api/conversation/"+conversationID+"/stream", handle)
}

func streamConversationURL(cc *clientConfig, client *http.Client, url string, handle func(streamResponseWire) bool) error {
	req, err := cc.newRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return httpResponseError(resp)
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024)
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data: ")
		if !ok {
			continue
		}
		var sr streamResponseWire
		if json.Unmarshal([]byte(data), &sr) != nil {
			continue
		}
		if handle(sr) {
			return nil
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("reading stream: %w", err)
	}
	return nil
}

// fatalf prints an error line to stderr and exits with status 1.
func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

// Run is the entry point for "shelley client [args...]".
func Run(args []string) {
	fs := flag.NewFlagSet("client", flag.ExitOnError)
	urlFlag := fs.String("url", defaultClientURL(), "Server URL (unix:///path, http://host:port, https://host:port)")
	var headerFlags multiFlag
	fs.Var(&headerFlags, "H", `Extra HTTP header ("Name: Value", can be repeated)`)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "EXPERIMENTAL: Shelley CLI client\n\n")
		fmt.Fprintf(fs.Output(), "Usage: shelley client [flags] <subcommand> [args...]\n\n")
		fmt.Fprintf(fs.Output(), "Flags:\n")
		fs.PrintDefaults()
		fmt.Fprintf(fs.Output(), "\nSubcommands:\n")
		fmt.Fprintf(fs.Output(), "  chat       Send a message (new or existing conversation)\n")
		fmt.Fprintf(fs.Output(), "  read       Read conversation messages\n")
		fmt.Fprintf(fs.Output(), "  list       List conversations\n")
		fmt.Fprintf(fs.Output(), "  search     Search conversations by content\n")
		fmt.Fprintf(fs.Output(), "  cancel     Cancel a running conversation (and its subagents)\n")
		fmt.Fprintf(fs.Output(), "  fork       Fork a conversation (optionally at a message or sequence ID)\n")
		fmt.Fprintf(fs.Output(), "  subagents  List a conversation's subagents\n")
		fmt.Fprintf(fs.Output(), "  profiles   List settings profiles\n")
		fmt.Fprintf(fs.Output(), "  tag        Show/add/remove a conversation's tags\n")
		fmt.Fprintf(fs.Output(), "  tags       List tags already in use\n")
		fmt.Fprintf(fs.Output(), "  archive    Archive a conversation\n")
		fmt.Fprintf(fs.Output(), "  help       Print detailed help\n")
	}
	fs.Parse(args)

	headers := make(map[string]string)
	for _, h := range headerFlags {
		parts := strings.SplitN(h, ":", 2)
		if len(parts) != 2 {
			fatalf("Error: invalid header %q (expected \"Name: Value\")", h)
		}
		headers[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
	}

	cc := &clientConfig{serverURL: *urlFlag, headers: headers}

	subArgs := fs.Args()
	if len(subArgs) == 0 {
		fs.Usage()
		os.Exit(1)
	}

	switch subArgs[0] {
	case "chat":
		cmdChat(cc, subArgs[1:])
	case "read":
		cmdRead(cc, subArgs[1:])
	case "list":
		cmdList(cc, subArgs[1:])
	case "search":
		cmdSearch(cc, subArgs[1:])
	case "cancel":
		cmdCancel(cc, subArgs[1:])
	case "fork":
		cmdFork(cc, subArgs[1:])
	case "subagents":
		cmdSubagents(cc, subArgs[1:])
	case "profiles":
		cmdProfiles(cc, subArgs[1:])
	case "tag":
		cmdTag(cc, subArgs[1:])
	case "tags":
		cmdTags(cc, subArgs[1:])
	case "archive":
		cmdArchive(cc, subArgs[1:])
	case "help":
		cmdHelp()
	default:
		fmt.Fprintf(os.Stderr, "Unknown subcommand: %s\n", subArgs[0])
		fs.Usage()
		os.Exit(1)
	}
}

func buildChatRequestBody(prompt, model, cwd string, disableNotifications bool, targetConversationID string) map[string]any {
	reqBody := map[string]any{"message": prompt}
	if model != "" {
		reqBody["model"] = model
	}
	if cwd != "" {
		reqBody["cwd"] = cwd
	}
	if disableNotifications {
		reqBody["conversation_options"] = map[string]any{"disable_notifications": true}
	}

	// Commands run by Shelley tools know which conversation launched them.
	// Carry that provenance when they chat into a different conversation; the
	// server validates that sender and target are a direct managed-child/parent
	// pair before recording any label.
	senderConversationID := os.Getenv("SHELLEY_CONVERSATION_ID")
	if targetConversationID != "" && senderConversationID != "" && senderConversationID != targetConversationID {
		reqBody["sender_conversation_id"] = senderConversationID
	}
	return reqBody
}

func cmdChat(cc *clientConfig, args []string) {
	fs := flag.NewFlagSet("client chat", flag.ExitOnError)
	prompt := fs.String("p", "", "Message to send (required)")
	convID := fs.String("c", "", "Conversation ID to continue (creates new if omitted)")
	model := fs.String("model", "", "Model to use (server default if empty)")
	cwd := fs.String("cwd", "", "Working directory for the conversation")
	profile := fs.String("profile", "", "Settings profile for a new conversation")
	reasoning := fs.String("reasoning", "", "Reasoning level for a new conversation (off, minimal, low, medium, high, xhigh, max)")
	var skills multiFlag
	fs.Var(&skills, "skill", "Skill to include with the message (repeatable)")
	var toolOverrides toolOverridesFlag
	fs.Var(&toolOverrides, "tool", "Tool override for a new conversation (NAME=on|off, repeatable)")
	noTools := fs.Bool("no-tools", false, "Disable all tools for a new conversation (-tool NAME=on can re-enable one)")
	var tags multiFlag
	fs.Var(&tags, "tag", "Tag to add to the conversation (repeatable)")
	ephemeral := fs.Bool("ephemeral", false, "Wait for end of turn, then archive the conversation (for cron-style cleanup)")
	wait := fs.Bool("wait", false, "Wait for end of turn, print its result as a second JSON line, and exit 1 if it ended in an error")
	noNotify := fs.Bool("disable-notifications", false, "Disable end-of-turn notifications for this conversation (new conversations only)")
	braille := fs.Bool("braille", false, "Ask for a short labelled report, check its figures against the turn's tool output, and print it as plain text for a 40-cell braille display (implies -wait; the conversation ID goes to stderr)")
	fs.Parse(args)

	if *prompt == "" {
		fatalf("Error: -p PROMPT is required")
	}
	if *braille {
		*wait = true
		*prompt += brailleInstruction
	}

	conversationOptions, err := buildConversationOptions(*profile, *reasoning, toolOverrides, *noTools, *noNotify)
	if err != nil {
		fatalf("Error: %v", err)
	}
	if err := validateChatTarget(*convID, conversationOptions); err != nil {
		fatalf("Error: %v", err)
	}

	client, baseURL, err := cc.newHTTPClient()
	if err != nil {
		fatalf("Error: %v", err)
	}

	// Default cwd to the caller's working directory for new conversations,
	// so the server doesn't fall back to its own cwd (which may be unrelated
	// and cause expensive filesystem walks).
	effectiveCwd := *cwd
	if effectiveCwd == "" && *convID == "" {
		if wd, err := os.Getwd(); err == nil {
			effectiveCwd = wd
		}
	}

	// What -wait waits for starts after the conversation's last row now.
	var sentAfter int64
	if *convID != "" && (*wait || *ephemeral) {
		if sentAfter, err = lastSequenceID(cc, client, baseURL, *convID); err != nil {
			fatalf("Error: %v", err)
		}
	}

	reqBody := buildChatRequestBody(*prompt, *model, effectiveCwd, *noNotify, *convID)
	if conversationOptions != nil {
		reqBody["conversation_options"] = conversationOptions
	}
	if len(skills) > 0 {
		reqBody["skills"] = []string(skills)
	}

	var apiURL string
	if *convID != "" {
		apiURL = baseURL + "/api/conversation/" + *convID + "/chat"
	} else {
		apiURL = baseURL + "/api/conversations/new"
	}
	var respBody map[string]any
	if err := cc.doJSON(client, http.MethodPost, apiURL, reqBody, &respBody); err != nil {
		fatalf("Error: %v", err)
	}

	cid := respBody["conversation_id"]
	if cid == nil {
		cid = *convID // when continuing, the chat endpoint doesn't echo the ID back
	}
	cidStr, _ := cid.(string)
	output := map[string]any{
		"conversation_id": cid,
	}
	if slug, ok := respBody["slug"]; ok {
		output["slug"] = slug
	}
	var postSendErr error
	if len(tags) > 0 {
		if cidStr == "" {
			postSendErr = fmt.Errorf("Error: -tag could not determine conversation ID")
		} else {
			next := normalizeTagList(tags)
			if *convID != "" {
				current, err := fetchConversationTags(cc, client, baseURL, cidStr)
				if err != nil {
					postSendErr = fmt.Errorf("Error adding tags: %w", err)
				} else {
					next = mergeTags(current, next)
				}
			}
			if postSendErr == nil {
				updated, err := setConversationTags(cc, client, baseURL, cidStr, next)
				if err != nil {
					postSendErr = fmt.Errorf("Error adding tags: %w", err)
				} else {
					output["tags"] = updated
				}
			}
		}
	}

	if *braille {
		fmt.Fprintf(os.Stderr, "Conversation: %s\n", cidStr)
	} else if err := json.NewEncoder(os.Stdout).Encode(output); err != nil {
		fatalf("Error writing response: %v", err)
	}
	if postSendErr != nil {
		fatalf("%v", postSendErr)
	}

	if !*wait && !*ephemeral {
		return
	}
	if cidStr == "" {
		fatalf("Error: -wait and -ephemeral could not determine conversation ID")
	}
	// A /goal command that only reads or stops the goal starts no turn: its
	// reply is the row it recorded, and there is nothing to wait for.
	if respBody["status"] == "goal-command" {
		var result chatResult
		if *wait {
			if result, err = goalCommandResult(cc, client, baseURL, cidStr, sentAfter); err != nil {
				fatalf("Error: %v", err)
			}
			if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
				fatalf("Error writing result: %v", err)
			}
		}
		if *ephemeral {
			archiveConversation(cc, client, baseURL, cidStr)
		}
		return
	}
	// /check answers with the id of the second reader's row to come.
	if respBody["status"] == "check-command" {
		messageID, _ := respBody["message_id"].(string)
		var result chatResult
		if *wait {
			if result, err = checkCommandResult(cc, client, baseURL, cidStr, sentAfter, messageID); err != nil {
				fatalf("Error: %v", err)
			}
			if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
				fatalf("Error writing result: %v", err)
			}
		}
		if *ephemeral {
			archiveConversation(cc, client, baseURL, cidStr)
		}
		if result.Status == "error" {
			os.Exit(1)
		}
		return
	}
	// The chat API names the row that records our message; a new
	// conversation has no earlier turn to mistake for ours.
	var end messageWire
	if messageID, _ := respBody["message_id"].(string); messageID != "" {
		end, err = waitForTurnOf(cc, client, baseURL, cidStr, sentAfter, messageID)
	} else {
		end, err = waitForEndOfTurn(cc, client, baseURL, cidStr, sentAfter)
	}
	if err != nil {
		fatalf("Error: %v", err)
	}
	var result chatResult
	if *wait {
		if result, err = turnResult(cc, client, baseURL, cidStr, end); err != nil {
			fatalf("Error: %v", err)
		}
		if *braille {
			outputs, err := turnToolOutputs(cc, client, baseURL, cidStr, sentAfter, end.SequenceID)
			if err != nil {
				fatalf("Error: %v", err)
			}
			for _, line := range brailleResult(result, outputs) {
				fmt.Println(line)
			}
		} else if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
			fatalf("Error writing result: %v", err)
		}
	}
	if *ephemeral {
		archiveConversation(cc, client, baseURL, cidStr)
	}
	if result.Status == "error" {
		os.Exit(1)
	}
}

// chatResult is what chat -wait prints once the turn ends.
type chatResult struct {
	ConversationID string `json:"conversation_id"`
	// Status is "done", or "error" when the turn ended in an error.
	Status string `json:"status"`
	// ErrorType says which error ("llm_request", "truncation", "refusal").
	ErrorType string `json:"error_type,omitempty"`
	// Reply is the text of the message that ended the turn.
	Reply string `json:"reply"`
	// CostUSD is the conversation's cost so far, subagents included.
	CostUSD float64 `json:"cost_usd"`
}

// turnResult describes the turn that end ended, with the conversation's cost.
func turnResult(cc *clientConfig, client *http.Client, baseURL, conversationID string, end messageWire) (chatResult, error) {
	usage, err := collectConversationUsage(cc, client, baseURL, conversationID)
	if err != nil {
		return chatResult{}, err
	}
	result := chatResult{ConversationID: conversationID, Status: "done", Reply: simplifyMessage(end).Text, CostUSD: usage.CostUSD}
	if end.LlmData != nil {
		var m struct{ ErrorType string }
		if err := json.Unmarshal([]byte(*end.LlmData), &m); err != nil {
			return chatResult{}, fmt.Errorf("message %d llm_data: %w", end.SequenceID, err)
		}
		result.ErrorType = m.ErrorType
	}
	if end.Type == "error" || result.ErrorType != "" {
		result.Status = "error"
	}
	return result, nil
}

// lastSequenceID is the sequence id of the conversation's last row, 0 if it
// has none. It reads the newest page only (?tail=1), whose max_sequence_id
// covers any bookkeeping rows after the newest visible message.
func lastSequenceID(cc *clientConfig, client *http.Client, baseURL, conversationID string) (int64, error) {
	var page streamResponseWire
	err := cc.doJSON(client, http.MethodGet, baseURL+"/api/conversation/"+conversationID+"?tail=1", nil, &page)
	return page.MaxSequenceID, err
}

// goalCommandResult describes the reply a /goal command recorded after row
// sentAfter, with the conversation's cost.
func goalCommandResult(cc *clientConfig, client *http.Client, baseURL, conversationID string, sentAfter int64) (chatResult, error) {
	var snapshot streamResponseWire
	url := fmt.Sprintf("%s/api/conversation/%s?last_sequence_id=%d", baseURL, conversationID, sentAfter)
	if err := cc.doJSON(client, http.MethodGet, url, nil, &snapshot); err != nil {
		return chatResult{}, err
	}
	if len(snapshot.Messages) == 0 {
		return chatResult{}, fmt.Errorf("the /goal command recorded no reply")
	}
	return turnResult(cc, client, baseURL, conversationID, snapshot.Messages[len(snapshot.Messages)-1])
}

// checkCommandResult streams the conversation from row sentAfter on until
// /check records its row, messageID, and reports it; a check that could not
// run is an error.
func checkCommandResult(cc *clientConfig, client *http.Client, baseURL, conversationID string, sentAfter int64, messageID string) (chatResult, error) {
	var row messageWire
	url := fmt.Sprintf("%s/api/conversation/%s/stream?last_sequence_id=%d", baseURL, conversationID, sentAfter)
	err := streamConversationURL(cc, client, url, func(sr streamResponseWire) bool {
		for _, msg := range sr.Messages {
			if msg.MessageID == messageID {
				row = msg
				return true
			}
		}
		return false
	})
	if err == nil && row.SequenceID == 0 {
		err = errStreamEndedEarly
	}
	if err != nil {
		return chatResult{}, err
	}
	result, err := turnResult(cc, client, baseURL, conversationID, row)
	if err != nil {
		return chatResult{}, err
	}
	var data struct{ Failed bool }
	if row.UserData != nil {
		if err := json.Unmarshal([]byte(*row.UserData), &data); err != nil {
			return chatResult{}, fmt.Errorf("check row user_data: %w", err)
		}
	}
	if data.Failed {
		result.Status = "error"
	}
	return result, nil
}

// waitForEndOfTurn streams the conversation until the agent's turn ends and
// returns the message that ended it. Rows at or before sentAfter belong to
// earlier turns and are skipped.
func waitForEndOfTurn(cc *clientConfig, client *http.Client, baseURL, conversationID string, sentAfter int64) (messageWire, error) {
	var end messageWire
	err := streamConversation(cc, client, baseURL, conversationID, func(sr streamResponseWire) bool {
		for _, msg := range sr.Messages {
			if msg.SequenceID > sentAfter && endsTurn(msg) {
				end = msg
				return true
			}
		}
		return false
	})
	if err == nil && end.SequenceID == 0 {
		err = errStreamEndedEarly
	}
	return end, err
}

// errStreamEndedEarly is the wait helpers' error when the stream closes
// (the server restarted, a proxy cut it) before the turn they wait for ends.
var errStreamEndedEarly = errors.New("the stream ended before the turn ended")

// waitForTurnOf streams the conversation from row sentAfter on until the turn
// that answers message messageID ends, and returns the message that ended it.
// The message may wait in the queue behind a running turn, whose end comes
// first and is skipped. If it leaves the queue without being recorded (the
// user removed it), waitForTurnOf fails instead of waiting forever.
func waitForTurnOf(cc *clientConfig, client *http.Client, baseURL, conversationID string, sentAfter int64, messageID string) (messageWire, error) {
	own := int64(-1)
	var ends []messageWire
	var end messageWire
	var waitErr error
	found := func() bool {
		for _, e := range ends {
			if e.SequenceID > own {
				end = e
				return true
			}
		}
		return false
	}
	see := func(messages []messageWire) {
		for _, msg := range messages {
			if msg.MessageID == messageID {
				own = msg.SequenceID
			}
			if endsTurn(msg) {
				ends = append(ends, msg)
			}
		}
	}
	url := fmt.Sprintf("%s/api/conversation/%s/stream?last_sequence_id=%d", baseURL, conversationID, sentAfter)
	err := streamConversationURL(cc, client, url, func(sr streamResponseWire) bool {
		see(sr.Messages)
		if own >= 0 {
			return found()
		}
		if len(sr.Conversation) == 0 {
			return false
		}
		queued, err := queuedMessageIDs(sr.Conversation)
		if err != nil {
			waitErr = err
			return true
		}
		if queued[messageID] {
			return false
		}
		// Not queued and not seen in this frame, which may be stale or come
		// before the drain's row: ask for the rows and the queue as they are
		// now before giving up.
		var now streamResponseWire
		if err := cc.doJSON(client, http.MethodGet, fmt.Sprintf("%s/api/conversation/%s?last_sequence_id=%d", baseURL, conversationID, sentAfter), nil, &now); err != nil {
			waitErr = err
			return true
		}
		see(now.Messages)
		if own >= 0 {
			return found()
		}
		if queued, err = queuedMessageIDs(now.Conversation); err != nil {
			waitErr = err
			return true
		}
		if !queued[messageID] {
			waitErr = fmt.Errorf("message %s left the queue without being sent", messageID)
			return true
		}
		return false
	})
	if waitErr != nil {
		return messageWire{}, waitErr
	}
	if err == nil && end.SequenceID == 0 {
		err = errStreamEndedEarly
	}
	return end, err
}

// queuedMessageIDs returns the ids in a conversation row's queued_messages.
func queuedMessageIDs(conversation json.RawMessage) (map[string]bool, error) {
	var row struct {
		QueuedMessages string `json:"queued_messages"`
	}
	if err := json.Unmarshal(conversation, &row); err != nil {
		return nil, fmt.Errorf("conversation: %w", err)
	}
	var queued []struct {
		ID string `json:"id"`
	}
	if row.QueuedMessages != "" {
		if err := json.Unmarshal([]byte(row.QueuedMessages), &queued); err != nil {
			return nil, fmt.Errorf("queued_messages: %w", err)
		}
	}
	ids := make(map[string]bool, len(queued))
	for _, q := range queued {
		ids[q.ID] = true
	}
	return ids, nil
}

// endsTurn reports whether msg ended the agent's turn. The API sets
// end_of_turn only on agent rows; an error row says so in its llm_data.
func endsTurn(msg messageWire) bool {
	switch msg.Type {
	case "agent":
		return msg.EndOfTurn != nil && *msg.EndOfTurn
	case "error":
		var m struct{ EndOfTurn bool }
		return msg.LlmData != nil && json.Unmarshal([]byte(*msg.LlmData), &m) == nil && m.EndOfTurn
	}
	return false
}

func archiveConversation(cc *clientConfig, client *http.Client, baseURL, conversationID string) {
	if err := cc.doJSON(client, http.MethodPost, baseURL+"/api/conversation/"+conversationID+"/archive", nil, nil); err != nil {
		fatalf("Error archiving: %v", err)
	}
}

// streamEvent is the simplified output format for read.
type streamEvent struct {
	SequenceID  int64        `json:"sequence_id"`
	Type        string       `json:"type"`
	Text        string       `json:"text,omitempty"`
	ToolCalls   []toolCall   `json:"tool_calls,omitempty"`
	ToolResults []toolResult `json:"tool_results,omitempty"`
	EndOfTurn   bool         `json:"end_of_turn"`
}

type toolCall struct {
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input,omitempty"`
}

type toolResult struct {
	Text  string `json:"text,omitempty"`
	Error bool   `json:"error,omitempty"`
}

func cmdRead(cc *clientConfig, args []string) {
	fs := flag.NewFlagSet("client read", flag.ExitOnError)
	wait := fs.Bool("wait", false, "Wait for agent turn to finish (stream new messages)")
	full := fs.Bool("full", false, "Emit complete message records with parsed JSON payloads and conversation metadata")
	usage := fs.Bool("usage", false, "Emit one aggregate usage object (including descendant conversations)")
	rangeFlag := fs.String("range", "", "Only the messages with sequence_id FROM-TO, or one sequence_id")
	fs.Parse(args)

	if fs.NArg() == 0 {
		fatalf("Usage: shelley client read [-wait | -range FROM-TO] [-full | -usage] CONVERSATION_ID")
	}
	if *usage && (*wait || *full) {
		fatalf("Error: -usage cannot be combined with -wait or -full")
	}
	var seqs seqRange
	if *rangeFlag != "" {
		if *wait || *usage {
			fatalf("Error: -range cannot be combined with -wait or -usage")
		}
		var err error
		if seqs, err = parseSeqRange(*rangeFlag); err != nil {
			fatalf("Error: %v", err)
		}
	}
	conversationID := fs.Arg(0)

	client, baseURL, err := cc.newHTTPClient()
	if err != nil {
		fatalf("Error: %v", err)
	}

	switch {
	case *usage:
		summary, err := collectConversationUsage(cc, client, baseURL, conversationID)
		if err != nil {
			fatalf("Error: %v", err)
		}
		if err := json.NewEncoder(os.Stdout).Encode(summary); err != nil {
			fatalf("Error writing usage: %v", err)
		}
	case *wait:
		readStream(cc, client, baseURL, conversationID, *full)
	default:
		readSnapshot(cc, client, baseURL, conversationID, *full, seqs)
	}
}

// seqRange selects messages by sequence_id, from through to; the zero value
// selects them all.
type seqRange struct{ from, to int64 }

// parseSeqRange parses "FROM-TO" or a single "N".
func parseSeqRange(s string) (seqRange, error) {
	fromStr, toStr, isRange := strings.Cut(s, "-")
	if !isRange {
		toStr = fromStr
	}
	from, err1 := strconv.ParseInt(fromStr, 10, 64)
	to, err2 := strconv.ParseInt(toStr, 10, 64)
	if err1 != nil || err2 != nil || from < 1 || to < from {
		return seqRange{}, fmt.Errorf("-range must be FROM-TO or N, with 1 <= FROM <= TO: %q", s)
	}
	return seqRange{from, to}, nil
}

// readRange returns the conversation snapshot holding only the messages in seqs.
func readRange(cc *clientConfig, client *http.Client, baseURL, conversationID string, seqs seqRange) (streamResponseWire, error) {
	sr, err := fetchConversationSnapshot(cc, client, baseURL, conversationID, max(seqs.from-1, 0))
	if err != nil || seqs.to == 0 {
		return sr, err
	}
	sr.Messages = slices.DeleteFunc(sr.Messages, func(m messageWire) bool { return m.SequenceID > seqs.to })
	return sr, nil
}

func readSnapshot(cc *clientConfig, client *http.Client, baseURL, conversationID string, full bool, seqs seqRange) {
	sr, err := readRange(cc, client, baseURL, conversationID, seqs)
	if err != nil {
		fatalf("Error: %v", err)
	}

	if full {
		conversation, err := decodeRawJSON(sr.Conversation)
		if err != nil {
			fatalf("Error parsing conversation metadata: %v", err)
		}
		for _, msg := range sr.Messages {
			record, err := fullMessage(msg, conversation)
			if err != nil {
				fatalf("Error parsing response: %v", err)
			}
			if err := json.NewEncoder(os.Stdout).Encode(record); err != nil {
				fatalf("Error writing response: %v", err)
			}
		}
		return
	}

	for _, msg := range sr.Messages {
		json.NewEncoder(os.Stdout).Encode(simplifyMessage(msg))
	}
}

func readStream(cc *clientConfig, client *http.Client, baseURL, conversationID string, full bool) {
	var conversation any
	seenSeqIDs := make(map[int64]bool)
	err := streamConversation(cc, client, baseURL, conversationID, func(sr streamResponseWire) bool {
		if len(sr.Conversation) > 0 {
			var err error
			if conversation, err = decodeRawJSON(sr.Conversation); err != nil {
				fatalf("Error parsing conversation metadata: %v", err)
			}
		}
		for _, msg := range sr.Messages {
			if seenSeqIDs[msg.SequenceID] {
				continue
			}
			seenSeqIDs[msg.SequenceID] = true

			var record any = simplifyMessage(msg)
			if full {
				r, err := fullMessage(msg, conversation)
				if err != nil {
					fatalf("Error parsing response: %v", err)
				}
				record = r
			}
			if err := json.NewEncoder(os.Stdout).Encode(record); err != nil {
				fatalf("Error writing response: %v", err)
			}
			if endsTurn(msg) {
				return true
			}
		}
		return false
	})
	if err != nil {
		fatalf("Error: %v", err)
	}
}

func cmdList(cc *clientConfig, args []string) {
	fs := flag.NewFlagSet("client list", flag.ExitOnError)
	archived := fs.Bool("archived", false, "List archived conversations instead")
	limit := fs.Int("limit", 50, "Maximum number of conversations to return")
	query := fs.String("q", "", "Search query")
	fs.Parse(args)

	endpoint := "/api/conversations"
	if *archived {
		endpoint = "/api/conversations/archived"
	}
	params := fmt.Sprintf("?limit=%d", *limit)
	if *query != "" {
		params += "&q=" + url.QueryEscape(*query)
	}
	printConversations(cc, endpoint+params)
}

func cmdSearch(cc *clientConfig, args []string) {
	fs := flag.NewFlagSet("client search", flag.ExitOnError)
	limit := fs.Int("limit", 20, "Maximum number of messages")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: shelley client search [flags] QUERY\n\n")
		fmt.Fprintf(fs.Output(), "Search message text in every conversation, best first.\n\n")
		fmt.Fprintf(fs.Output(), "Flags:\n")
		fs.PrintDefaults()
	}
	fs.Parse(args)

	if fs.NArg() == 0 {
		fs.Usage()
		os.Exit(1)
	}
	client, baseURL, err := cc.newHTTPClient()
	if err != nil {
		fatalf("Error: %v", err)
	}
	hits, err := searchMessages(cc, client, baseURL, strings.Join(fs.Args(), " "), *limit)
	if err != nil {
		fatalf("Error: %v", err)
	}
	for _, hit := range hits {
		json.NewEncoder(os.Stdout).Encode(hit)
	}
}

// searchMessages returns the messages matching query, best first: each
// hit's conversation_id, slug, parent_conversation_id, generation,
// sequence_id, type and snippet.
func searchMessages(cc *clientConfig, client *http.Client, baseURL, query string, limit int) ([]json.RawMessage, error) {
	var hits []json.RawMessage
	err := cc.doJSON(client, http.MethodGet, fmt.Sprintf("%s/api/messages/search?q=%s&limit=%d", baseURL, url.QueryEscape(query), limit), nil, &hits)
	return hits, err
}

// printConversations prints one JSON summary line per conversation listed
// at path.
func printConversations(cc *clientConfig, path string) {
	client, baseURL, err := cc.newHTTPClient()
	if err != nil {
		fatalf("Error: %v", err)
	}
	var conversations []struct {
		ConversationID string  `json:"conversation_id"`
		Slug           *string `json:"slug"`
		CreatedAt      string  `json:"created_at"`
		UpdatedAt      string  `json:"updated_at"`
		Working        bool    `json:"working"`
		Model          *string `json:"model"`
	}
	if err := cc.doJSON(client, http.MethodGet, baseURL+path, nil, &conversations); err != nil {
		fatalf("Error: %v", err)
	}
	for _, c := range conversations {
		json.NewEncoder(os.Stdout).Encode(c)
	}
}

func cmdCancel(cc *clientConfig, args []string) {
	fs := flag.NewFlagSet("client cancel", flag.ExitOnError)
	fs.Parse(args)

	if fs.NArg() != 1 {
		fatalf("Usage: shelley client cancel CONVERSATION_ID")
	}
	conversationID := fs.Arg(0)

	client, baseURL, err := cc.newHTTPClient()
	if err != nil {
		fatalf("Error: %v", err)
	}
	var resp map[string]any
	if err := cc.doJSON(client, http.MethodPost, baseURL+"/api/conversation/"+url.PathEscape(conversationID)+"/cancel", nil, &resp); err != nil {
		fatalf("Error: %v", err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(resp); err != nil {
		fatalf("Error writing response: %v", err)
	}
}

func cmdFork(cc *clientConfig, args []string) {
	fs := flag.NewFlagSet("client fork", flag.ExitOnError)
	messageID := fs.String("message", "", "Message ID to fork at (forks the whole conversation if omitted)")
	seqID := fs.Int64("seq", 0, "Sequence ID to fork at (forks the whole conversation if omitted)")
	fs.Parse(args)

	if fs.NArg() != 1 {
		fatalf("Usage: shelley client fork [-message MESSAGE_ID | -seq SEQUENCE_ID] CONVERSATION_ID")
	}
	if *messageID != "" && *seqID != 0 {
		fatalf("Error: -message and -seq cannot be combined")
	}
	conversationID := fs.Arg(0)

	var body map[string]any
	if *messageID != "" {
		body = map[string]any{"message_id": *messageID}
	} else if *seqID != 0 {
		body = map[string]any{"sequence_id": *seqID}
	}

	client, baseURL, err := cc.newHTTPClient()
	if err != nil {
		fatalf("Error: %v", err)
	}
	var forked map[string]any
	if err := cc.doJSON(client, http.MethodPost, baseURL+"/api/conversation/"+url.PathEscape(conversationID)+"/fork", body, &forked); err != nil {
		fatalf("Error: %v", err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(forked); err != nil {
		fatalf("Error writing response: %v", err)
	}
}

func cmdSubagents(cc *clientConfig, args []string) {
	fs := flag.NewFlagSet("client subagents", flag.ExitOnError)
	fs.Parse(args)

	if fs.NArg() != 1 {
		fatalf("Usage: shelley client subagents CONVERSATION_ID")
	}
	conversationID := fs.Arg(0)

	client, baseURL, err := cc.newHTTPClient()
	if err != nil {
		fatalf("Error: %v", err)
	}
	var subagents []struct {
		ConversationID string  `json:"conversation_id"`
		Slug           *string `json:"slug"`
		CreatedAt      string  `json:"created_at"`
		UpdatedAt      string  `json:"updated_at"`
		AgentWorking   bool    `json:"agent_working"`
		Model          *string `json:"model"`
	}
	if err := cc.doJSON(client, http.MethodGet, baseURL+"/api/conversation/"+url.PathEscape(conversationID)+"/subagents", nil, &subagents); err != nil {
		fatalf("Error: %v", err)
	}
	enc := json.NewEncoder(os.Stdout)
	for _, s := range subagents {
		if err := enc.Encode(s); err != nil {
			fatalf("Error writing response: %v", err)
		}
	}
}

func cmdProfiles(cc *clientConfig, args []string) {
	fs := flag.NewFlagSet("client profiles", flag.ExitOnError)
	fs.Parse(args)

	if fs.NArg() != 0 {
		fatalf("Usage: shelley client profiles")
	}

	client, baseURL, err := cc.newHTTPClient()
	if err != nil {
		fatalf("Error: %v", err)
	}
	var profiles []map[string]any
	if err := cc.doJSON(client, http.MethodGet, baseURL+"/api/profiles", nil, &profiles); err != nil {
		fatalf("Error: %v", err)
	}
	enc := json.NewEncoder(os.Stdout)
	for _, p := range profiles {
		if err := enc.Encode(p); err != nil {
			fatalf("Error writing response: %v", err)
		}
	}
}

func cmdArchive(cc *clientConfig, args []string) {
	fs := flag.NewFlagSet("client archive", flag.ExitOnError)
	fs.Parse(args)

	if fs.NArg() == 0 {
		fatalf("Usage: shelley client archive CONVERSATION_ID")
	}
	conversationID := fs.Arg(0)

	client, baseURL, err := cc.newHTTPClient()
	if err != nil {
		fatalf("Error: %v", err)
	}
	archiveConversation(cc, client, baseURL, conversationID)
	fmt.Fprintf(os.Stderr, "Archived %s\n", conversationID)
}

// --- Wire types for JSON parsing ---

type streamResponseWire struct {
	Messages      []messageWire   `json:"messages"`
	Conversation  json.RawMessage `json:"conversation"`
	Heartbeat     bool            `json:"heartbeat"`
	MaxSequenceID int64           `json:"max_sequence_id"`
}

type messageWire struct {
	MessageID           string  `json:"message_id"`
	ConversationID      string  `json:"conversation_id"`
	SequenceID          int64   `json:"sequence_id"`
	Type                string  `json:"type"`
	LlmData             *string `json:"llm_data,omitempty"`
	UserData            *string `json:"user_data,omitempty"`
	UsageData           *string `json:"usage_data,omitempty"`
	OtherUsageData      *string `json:"other_usage_data,omitempty"`
	CreatedAt           string  `json:"created_at"`
	DisplayData         *string `json:"display_data,omitempty"`
	Generation          int64   `json:"generation"`
	EndOfTurn           *bool   `json:"end_of_turn,omitempty"`
	LLMAPIURL           *string `json:"llm_api_url,omitempty"`
	ModelName           *string `json:"model_name,omitempty"`
	ForkedFromMessageID *string `json:"forked_from_message_id,omitempty"`
	UserEmail           *string `json:"user_email,omitempty"`
}

type llmMessageWire struct {
	Content []llmContentWire `json:"Content"`
}

type llmContentWire struct {
	Type       int              `json:"Type"`
	Text       string           `json:"Text,omitempty"`
	ToolName   string           `json:"ToolName,omitempty"`
	ToolInput  json.RawMessage  `json:"ToolInput,omitempty"`
	ToolError  bool             `json:"ToolError,omitempty"`
	ToolResult []llmContentWire `json:"ToolResult,omitempty"`
}

// Content type constants matching llm.ContentType iota values from llm/llm.go.
const (
	contentTypeText       = 2
	contentTypeToolUse    = 5
	contentTypeToolResult = 6
)

func simplifyMessage(msg messageWire) streamEvent {
	event := streamEvent{
		SequenceID: msg.SequenceID,
		Type:       msg.Type,
	}

	if msg.EndOfTurn != nil {
		event.EndOfTurn = *msg.EndOfTurn
	}

	if msg.LlmData == nil {
		return event
	}

	var llmMsg llmMessageWire
	if err := json.Unmarshal([]byte(*msg.LlmData), &llmMsg); err != nil {
		return event
	}

	var texts []string
	for _, c := range llmMsg.Content {
		switch c.Type {
		case contentTypeText:
			if c.Text != "" {
				texts = append(texts, c.Text)
			}
		case contentTypeToolUse:
			event.ToolCalls = append(event.ToolCalls, toolCall{Name: c.ToolName, Input: c.ToolInput})
		case contentTypeToolResult:
			var out []string
			for _, r := range c.ToolResult {
				if r.Type == contentTypeText && r.Text != "" {
					out = append(out, r.Text)
				}
			}
			event.ToolResults = append(event.ToolResults, toolResult{Text: strings.Join(out, "\n"), Error: c.ToolError})
		}
	}
	event.Text = strings.Join(texts, "\n")

	return event
}

func cmdHelp() {
	fmt.Printf(`EXPERIMENTAL: Shelley CLI Client

Usage:
  shelley client [flags] <subcommand> [args...]

Flags:
  -url URL     Server URL (default: unix://$SHELLEY_SOCKET if set, else unix://%s)
  -H HEADER    Extra HTTP header "Name: Value" (can be repeated)

Subcommands:
  chat -p PROMPT [-c CONVERSATION_ID] [-model MODEL] [-cwd DIR]
       [-profile PROFILE] [-reasoning LEVEL] [-skill NAME ...]
       [-tool NAME=on|off ...] [-no-tools] [-tag TAG ...]
       [-wait] [-ephemeral] [-disable-notifications]
      Send a message. Creates a new conversation unless -c is given.
      Prints JSON with conversation_id to stdout.
      With -wait, waits for the agent turn to end and prints a second JSON
      line: status ("done" or "error"), error_type, the reply that ended the
      turn, and cost_usd for the conversation so far, subagents included.
      It exits 1 when the turn ended in an error.
      -profile names a settings profile for a new conversation.
      -reasoning accepts off, minimal, low, medium, high, xhigh, or max.
      -skill is repeatable and includes the named skill(s) with the message.
      -tool is repeatable; unspecified tools keep their server defaults.
      -no-tools disables every tool, while -tool NAME=on can re-enable one.
      Profile, reasoning, and tool options apply to new conversations only.
      -tag is repeatable and adds tags after the message is accepted; it also
      works when continuing an existing conversation.
      With -ephemeral, waits for the agent turn to end and then archives
      the conversation (useful for cron-style invocations that clean up
      after themselves).
      With -disable-notifications, disables end-of-turn notifications (push,
      email, discord, ntfy) for the conversation. New conversations only.

  read [-wait | -range FROM-TO] [-full | -usage] CONVERSATION_ID
      Read all messages in a conversation as JSON lines: text, tool calls
      with their inputs, and tool results.
      With -range, only the messages with sequence_id FROM to TO (or one
      sequence_id), as search hits and compaction notes name them.
      With -wait, streams via SSE until the agent turn ends.
      With -full, emits complete API message records with parsed llm_data,
      content blocks, usage data, timestamps, model, and conversation metadata.
      With -usage, emits one aggregate usage object for the conversation and
      all descendant conversations, including per-model totals. input_tokens
      includes cache-creation tokens; cached_input_tokens is cache-read input.
      raw_input_tokens and both native cache fields are also included;
      cost_usd is the summed model cost.

  list [-archived] [-limit N] [-q QUERY]
      List conversations as JSON lines.

  search [-limit N] QUERY
      Search message text in every conversation, archived and subagent ones
      included. Prints one JSON line per message, best first:
      conversation_id, slug, parent_conversation_id, generation,
      sequence_id, type and a snippet.

  cancel CONVERSATION_ID
      Cancel a running conversation and any running subagents.
      Prints JSON with status and cancelled_subagents.

  fork [-message MESSAGE_ID | -seq SEQUENCE_ID] CONVERSATION_ID
      Fork a conversation at the given message/sequence ID (or the full
      conversation if neither is given). Prints the new conversation as JSON.

  subagents CONVERSATION_ID
      List a conversation's subagents as JSON lines.

  profiles
      List settings profiles as JSON lines.

  tag [-rm | -set] CONVERSATION_ID [TAG...]
      Show, add, or remove conversation tags. With no TAGs, prints the
      current list. Tags may be brand new or ones already in use on other
      conversations. -rm removes the listed tags; -set replaces the whole
      list (with no TAGs it clears them).
      Prints JSON with the resulting tag list.

  tags [-limit N]
      List the tags already in use across active and archived
      conversations, most-used first, as JSON lines ({tag, count}).
      Use it to pick an existing tag rather than inventing a near-duplicate.

  archive CONVERSATION_ID
      Archive a conversation.

  help
      Print this help text.

Connecting over HTTP with auth headers:
  shelley client -url http://localhost:9999 -H "X-Exedev-Userid: user" list

Examples:
  # Start a high-reasoning conversation without bash, tagged benchmark
  ID=$(shelley client chat -model glm-5.3-fireworks -reasoning high \
    -tool bash=off -tag benchmark -p "list files" | jq -r .conversation_id)
  shelley client read -wait "$ID"

  # Read complete records or aggregate usage
  shelley client read -full "$ID"
  shelley client read -usage "$ID"

  # Continue a conversation
  shelley client chat -c "$ID" -p "now count them"

  # Read current state
  shelley client read "$ID"

NOTE: This feature is EXPERIMENTAL and may change without notice.
`, socketpath.Default())
}
