package agent

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/Autumn-27/norma/harness"
)

// terminalMeta carries the structured twin of terminalText so the UI can render the
// interruption in the viewer's language while the summary/detail strings stay in the
// upstream wording the planner reads back.
func TestTerminalMetaCarriesAbortCodeStageAndTool(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(AbortKilledByPlanner)
	trace := &runTrace{startedAt: time.Now().Add(-90 * time.Second)}
	trace.start("tu_1", "Bash", `{"command":"nmap -p- 10.0.0.1"}`)
	raw := terminalMeta(ctx, &harness.Terminal{Reason: harness.ReasonAbortedTools, Err: context.Canceled, Turns: 7, Text: "部分输出"}, trace)
	var got struct{ Terminal TerminalInfo }
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("metadata is not JSON: %v (%s)", err, raw)
	}
	m := got.Terminal
	if m.Reason != "aborted_tools" || !m.Aborted || m.AbortCode != "killed_by_planner" || m.Stage != "tools" {
		t.Fatalf("unexpected terminal metadata: %+v", m)
	}
	if m.Turns != 7 || m.Tool != "Bash" || !m.ToolPending || m.ToolInput == "" || m.PartialOutput != "部分输出" {
		t.Fatalf("progress/tool fields missing: %+v", m)
	}
	if m.DurationMs < 89_000 {
		t.Fatalf("duration not recorded: %d", m.DurationMs)
	}
	if m.AbortText != "" {
		t.Fatalf("named causes must be translated by code, not shipped as text: %q", m.AbortText)
	}
}

func TestTerminalMetaCompletedRun(t *testing.T) {
	raw := terminalMeta(context.Background(), &harness.Terminal{Reason: harness.ReasonMaxTurns, Turns: 30}, &runTrace{startedAt: time.Now()})
	var got struct{ Terminal TerminalInfo }
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Terminal.Reason != "max_turns" || got.Terminal.Aborted || got.Terminal.AbortCode != "" || got.Terminal.Tool != "" {
		t.Fatalf("unexpected metadata for a budget stop: %+v", got.Terminal)
	}
}

// Every abort cause code and terminal reason the backend can emit needs a display
// translation in every locale, or the UI silently falls back to the generic text.
// The codes are read from the sources so a new upstream cause fails here.
func TestTerminalTranslationsCoverEveryCode(t *testing.T) {
	codeRe := regexp.MustCompile(`(?:cause|Causef)\("([a-z_]+)"`)
	codes := map[string]bool{"deadline_exceeded": true, "canceled_no_cause": true}
	for _, src := range []string{"cancelcause.go", "../server/goals.go"} {
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range codeRe.FindAllStringSubmatch(string(b), -1) {
			codes[m[1]] = true
		}
	}
	if len(codes) < 18 {
		t.Fatalf("found only %d cause codes; the scan is broken", len(codes))
	}
	for _, loc := range []string{"ko", "en", "zh", "es", "ja"} {
		b, err := os.ReadFile("../web/messages/" + loc + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var msgs struct {
			TerminalReason struct {
				Hint  map[string]string `json:"hint"`
				Cause map[string]struct {
					Short string `json:"short"`
					Text  string `json:"text"`
				} `json:"cause"`
			} `json:"terminalReason"`
		}
		if err := json.Unmarshal(b, &msgs); err != nil {
			t.Fatalf("%s.json: %v", loc, err)
		}
		for code := range codes {
			c, ok := msgs.TerminalReason.Cause[code]
			if !ok || c.Short == "" || c.Text == "" {
				t.Errorf("%s.json: terminalReason.cause.%s is missing", loc, code)
			}
		}
		for reason := range reasonHint {
			if msgs.TerminalReason.Hint[string(reason)] == "" {
				t.Errorf("%s.json: terminalReason.hint.%s is missing", loc, reason)
			}
		}
	}
}
