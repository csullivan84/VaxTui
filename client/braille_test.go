package client

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// The bound is never below the spec's hand-counted grade 2 cells for its
// five report lines, and they all fit a 40-cell display.
func TestBrailleCellsBoundsTheSpecLines(t *testing.T) {
	for _, tc := range []struct {
		line       string
		contracted int
	}{
		{"Bill: Xcel, due Oct 30, $84.12", 36},
		{"Autopay: on. Bank: no draft yet", 33},
		{"Quote p1 l7: Amount Due $84.12", 36},
		{"Did: nothing paid. Two checks agree", 33},
		{"Ask: pay now from checking? yes or no", 31},
	} {
		if got := brailleCells(tc.line); got < tc.contracted || got > brailleWidth {
			t.Errorf("brailleCells(%q) = %d, want between %d and %d", tc.line, got, tc.contracted, brailleWidth)
		}
	}
	// Capitals, numbers and symbols cost their indicators.
	for _, tc := range []struct {
		text  string
		cells int
	}{
		{"abc", 3},
		{"Abc", 4},
		{"ABC", 5},
		{"30", 3},
		{"$84.12", 8},
		{"50%", 5},
		{"y", 2},
	} {
		if got := brailleCells(tc.text); got != tc.cells {
			t.Errorf("brailleCells(%q) = %d, want %d", tc.text, got, tc.cells)
		}
	}
}

const billOutput = "XCEL ENERGY\nStatement date Oct 2\nAmount Due $84.12\nDue Oct 30\n"

func TestBrailleReportPassesAQuotedReport(t *testing.T) {
	reply := "Bill: Xcel, due Oct 30, $84.12\n" +
		"Quote: Amount Due $84.12\n" +
		"Quote: Due Oct 30\n" +
		"Did: nothing paid. Two checks agree\n" +
		"Ask: pay now from checking? yes or no"
	got := brailleReport(reply, []string{billOutput})
	if want := strings.Split(reply, "\n"); !slices.Equal(got, want) {
		t.Fatalf("report = %q, want it unchanged %q", got, want)
	}
}

// A figure with no identical string in a Quote line, or a Quote line that
// is not in the tool output, replaces the Did line and is named.
func TestBrailleReportFlagsDisagreement(t *testing.T) {
	reply := "Bill: Xcel, due Oct 30, $84.12\n" +
		"Quote: Amount Due $34.12\n" +
		"Quote: Due Oct 30\n" +
		"Did: nothing paid. Two checks agree\n" +
		"Ask: pay now from checking? yes or no"
	got := brailleReport(reply, []string{billOutput})
	want := []string{
		"Bill: Xcel, due Oct 30, $84.12",
		"Quote: Amount Due $34.12",
		"Quote: Due Oct 30",
		"Did: nothing. Checks DISAGREE",
		"Unquoted: $84.12",
		"Unsourced: Amount Due $34.12",
		"Ask: pay now from checking? yes or no",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("report = %q, want %q", got, want)
	}
}

// The client never invents the decision: a wrong last line, or a reply not
// in the format, is said to be wrong.
func TestBrailleReportFailsClosed(t *testing.T) {
	formatWrong := "Ask: format wrong. Read full reply? yes or no"
	for _, reply := range []string{
		"Bill: Xcel\nAsk: pay now? y/n",
		"Bill: Xcel\nDid: nothing",
		"Here is your bill.\nBill: Xcel\nAsk: pay now? yes or no",
		"",
	} {
		got := brailleReport(reply, nil)
		if got[len(got)-1] != formatWrong {
			t.Errorf("report of %q = %q, want it to end %q", reply, got, formatWrong)
		}
		for _, line := range got {
			if strings.Contains(line, "Here is") {
				t.Errorf("report of %q kept an unlabelled line: %q", reply, got)
			}
		}
	}
}

// A turn that ended in an error says so, with its error type, instead of
// blaming the format; the report is not checked.
func TestBrailleResultSaysTheTurnFailed(t *testing.T) {
	for _, tc := range []struct {
		errorType string
		want      []string
	}{
		{"llm_request", []string{"Error: turn failed, llm_request", "Ask: read full reply? yes or no"}},
		{"", []string{"Error: turn failed", "Ask: read full reply? yes or no"}},
	} {
		got := brailleResult(chatResult{Status: "error", ErrorType: tc.errorType, Reply: "Bill: Xcel\nAsk: pay now? yes or no"}, nil)
		if !slices.Equal(got, tc.want) {
			t.Errorf("result with error %q = %q, want %q", tc.errorType, got, tc.want)
		}
	}
	reply := "Did: nothing\nAsk: go on? yes or no"
	if got := brailleResult(chatResult{Status: "done", Reply: reply}, nil); !slices.Equal(got, brailleReport(reply, nil)) {
		t.Errorf("done result = %q, want the checked report", got)
	}
}

// A long line folds at a word, repeating its label, and no line passes 40
// cells.
func TestBrailleReportFoldsLongLines(t *testing.T) {
	reply := "Note: the statement also lists a late fee and a previous balance carried over from last month\n" +
		"Ask: read the fees? yes or no"
	got := brailleReport(reply, nil)
	if len(got) < 4 || got[len(got)-1] != "Ask: read the fees? yes or no" {
		t.Fatalf("report = %q, want the note folded over several lines", got)
	}
	for _, line := range got[:len(got)-1] {
		if !strings.HasPrefix(line, "Note: ") {
			t.Errorf("folded line %q does not repeat its label", line)
		}
	}
	for _, line := range got {
		if brailleCells(line) > brailleWidth {
			t.Errorf("line %q is %d cells", line, brailleCells(line))
		}
	}
}

// The quotes are checked against the tool output of the rows after the
// message was sent, up to the end of its turn.
func TestTurnToolOutputsReadsTheTurnsToolResults(t *testing.T) {
	_, cc, httpClient, baseURL := newRealServer(t)
	var resp map[string]any
	body := buildChatRequestBody("bash: echo Amount Due 84.12", "predictable", t.TempDir(), true, "")
	if err := cc.doJSON(httpClient, http.MethodPost, baseURL+"/api/conversations/new", body, &resp); err != nil {
		t.Fatal(err)
	}
	id, _ := resp["conversation_id"].(string)
	end, err := waitForEndOfTurn(cc, httpClient, baseURL, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	outputs, err := turnToolOutputs(cc, httpClient, baseURL, id, 0, end.SequenceID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(outputs, func(o string) bool { return strings.Contains(o, "Amount Due 84.12") }) {
		t.Fatalf("tool outputs = %q, want the bash output", outputs)
	}
}
