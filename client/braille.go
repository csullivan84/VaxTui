package client

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// chat -braille: the model writes a short labelled report, and the client
// checks it before printing it for a 40-cell braille display. Every figure
// in the report must appear as the same string in a Quote line, and every
// Quote line must be raw text from the turn's tool output; otherwise the
// Did line says the checks disagree. The last line must be the decision,
// "Ask: ... yes or no", spelt out because a lone y or n is a wordsign in
// grade 2 braille. The client never invents that decision: a report not in
// this format ends with brailleFormatWrong.

// brailleWidth is the display's cells per line.
const brailleWidth = 40

// brailleInstruction is appended to a chat -braille prompt.
const brailleInstruction = `

[Reply for a 40-cell braille display] Reply with only a short report, one fact per line, each line under 40 characters:
- Start every line with a one-word label and a colon, such as "Bill:", "Did:" or "Ask:".
- Copy every figure (amount, date, count) from the tool output on its own "Quote:" line, as raw text exactly as the tool output shows it. Put figures last on their line.
- Say on a "Did:" line what you did; say "Did: nothing" if you changed nothing.
- End with one line "Ask: <question>? yes or no". Write "yes or no" in full, never y or n.`

const (
	brailleFormatWrong = "Ask: format wrong. Read full reply? yes or no"
	brailleDisagree    = "Did: nothing. Checks DISAGREE"
	brailleReadReply   = "Ask: read full reply? yes or no"
)

// brailleResult returns the lines chat -braille prints for result: the
// checked report, or, for a turn that ended in an error, the error.
func brailleResult(result chatResult, toolOutputs []string) []string {
	if result.Status != "error" {
		return brailleReport(result.Reply, toolOutputs)
	}
	text := "turn failed"
	if result.ErrorType != "" {
		text += ", " + result.ErrorType
	}
	return append(brailleFold("Error", text), brailleReadReply)
}

// brailleLine is "Label: text", the label one word; a Quote line may name
// its source before the colon ("Quote p1 l7: ...").
var brailleLine = regexp.MustCompile(`^([A-Za-z]+)((?: [^:]*)?): (.*)$`)

// brailleFigure matches a figure: digits, with an optional currency sign,
// separators, decimals and percent sign.
var brailleFigure = regexp.MustCompile(`[$£€]?\d+(?:[.,]\d+)*%?`)

// brailleReport checks reply, the model's report, against toolOutputs and
// returns the lines to print, each at most brailleWidth cells.
func brailleReport(reply string, toolOutputs []string) []string {
	type line struct{ label, head, text string }
	var lines []line
	for raw := range strings.SplitSeq(strings.TrimSpace(reply), "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		m := brailleLine.FindStringSubmatch(raw)
		if m == nil {
			return []string{brailleFormatWrong}
		}
		lines = append(lines, line{label: m[1], head: m[1] + m[2], text: m[3]})
	}
	if len(lines) == 0 {
		return []string{brailleFormatWrong}
	}
	ask := lines[len(lines)-1]
	if ask.label != "Ask" || !strings.HasSuffix(strings.TrimRight(ask.text, ".?! "), "yes or no") {
		return []string{brailleFormatWrong}
	}
	lines = lines[:len(lines)-1]

	var quoted, unquoted, unsourced []string
	for _, l := range lines {
		if l.label != "Quote" {
			continue
		}
		quoted = append(quoted, brailleFigure.FindAllString(l.text, -1)...)
		if !slices.ContainsFunc(toolOutputs, func(out string) bool { return strings.Contains(out, l.text) }) {
			unsourced = append(unsourced, l.text)
		}
	}
	for _, l := range append(slices.Clone(lines), ask) {
		if l.label == "Quote" {
			continue
		}
		for _, f := range brailleFigure.FindAllString(l.text, -1) {
			if !slices.Contains(quoted, f) && !slices.Contains(unquoted, f) {
				unquoted = append(unquoted, f)
			}
		}
	}

	var out []string
	if len(unquoted) == 0 && len(unsourced) == 0 {
		for _, l := range lines {
			out = append(out, brailleFold(l.head, l.text)...)
		}
		return append(out, brailleFold(ask.head, ask.text)...)
	}
	for _, l := range lines {
		if l.label != "Did" {
			out = append(out, brailleFold(l.head, l.text)...)
		}
	}
	out = append(out, brailleDisagree)
	if len(unquoted) > 0 {
		out = append(out, brailleFold("Unquoted", strings.Join(unquoted, ", "))...)
	}
	for _, q := range unsourced {
		out = append(out, brailleFold("Unsourced", q)...)
	}
	return append(out, brailleFold(ask.head, ask.text)...)
}

// brailleFold folds "head: text" at words into lines of at most
// brailleWidth cells, each starting with head. A word too long for a line
// is cut.
func brailleFold(head, text string) []string {
	prefix := head + ": "
	var out []string
	cur := prefix
	for _, word := range strings.Fields(text) {
		next := cur + word
		if cur != prefix {
			next = cur + " " + word
		}
		if brailleCells(next) <= brailleWidth {
			cur = next
			continue
		}
		if cur != prefix {
			out = append(out, cur)
		}
		cur = prefix
		for _, r := range word {
			if brailleCells(cur+string(r)) > brailleWidth {
				out = append(out, cur)
				cur = prefix
			}
			cur += string(r)
		}
	}
	return append(out, cur)
}

// brailleCells is an upper bound on the cells text takes in uncontracted
// UEB, which contracted (grade 2) braille does not exceed: a cell per
// letter, digit, space and common punctuation mark; a capital indicator per
// capitalised word, two for a word in capitals; a numeric indicator per
// number; two cells for other ASCII symbols and three for anything else; a
// grade 1 indicator for a lone letter that is also a wordsign, or for a
// letter a to j right after a digit.
func brailleCells(text string) int {
	runes := []rune(text)
	cells := 0
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r < unicode.MaxASCII && unicode.IsLetter(r):
			j := i
			for j < len(runes) && runes[j] < unicode.MaxASCII && unicode.IsLetter(runes[j]) {
				j++
			}
			word := string(runes[i:j])
			cells += len(word)
			switch {
			case len(word) > 1 && strings.ToUpper(word) == word:
				cells += 2
			case unicode.IsUpper(r):
				cells++
			}
			lone := len(word) == 1 && !strings.ContainsRune("aAiIoO", r)
			afterDigit := i > 0 && unicode.IsDigit(runes[i-1]) && strings.ContainsRune("abcdefghijABCDEFGHIJ", r)
			if lone || afterDigit {
				cells++
			}
			i = j - 1
		case unicode.IsDigit(r):
			cells++ // the numeric indicator
			for i < len(runes) && (unicode.IsDigit(runes[i]) || (strings.ContainsRune(".,", runes[i]) && i+1 < len(runes) && unicode.IsDigit(runes[i+1]))) {
				cells++
				i++
			}
			i--
		case strings.ContainsRune(" ,.;:!?'-", r):
			cells++
		case r < unicode.MaxASCII:
			cells += 2
		default:
			cells += 3
		}
	}
	return cells
}

// turnToolOutputs returns the text of the tool results in conversationID's
// rows after sentAfter, through through.
func turnToolOutputs(cc *clientConfig, client *http.Client, baseURL, conversationID string, sentAfter, through int64) ([]string, error) {
	var snapshot streamResponseWire
	url := fmt.Sprintf("%s/api/conversation/%s?last_sequence_id=%d", baseURL, conversationID, sentAfter)
	if err := cc.doJSON(client, http.MethodGet, url, nil, &snapshot); err != nil {
		return nil, err
	}
	var outputs []string
	for _, msg := range snapshot.Messages {
		if msg.SequenceID > through || msg.LlmData == nil {
			continue
		}
		var m struct {
			Content []struct{ ToolResult []struct{ Text string } }
		}
		if err := json.Unmarshal([]byte(*msg.LlmData), &m); err != nil {
			return nil, fmt.Errorf("message %d llm_data: %w", msg.SequenceID, err)
		}
		for _, c := range m.Content {
			for _, r := range c.ToolResult {
				if r.Text != "" {
					outputs = append(outputs, r.Text)
				}
			}
		}
	}
	return outputs, nil
}
