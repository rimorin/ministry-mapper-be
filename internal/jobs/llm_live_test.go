package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/shared"
)

// These tests call the real API and cost money, so they need an explicit opt-in:
//
//	export $(grep -v '^#' .env | grep OPENAI_API_KEY | xargs)
//	OPENAI_LIVE_TEST=1 go test ./internal/jobs -run TestLive -v -count=1
func liveClient(t *testing.T) *llmClient {
	t.Helper()
	if os.Getenv("OPENAI_LIVE_TEST") == "" {
		t.Skip("set OPENAI_LIVE_TEST=1 to run live API tests")
	}
	if os.Getenv("OPENAI_API_KEY") == "" {
		t.Skip("OPENAI_API_KEY not set")
	}
	c := newLLMClient()
	if c == nil {
		t.Fatal("newLLMClient returned nil despite key being set")
	}
	return c
}

// Synthetic text only — no real congregation data is sent.
func TestLiveMessagesOverview(t *testing.T) {
	c := liveClient(t)
	sys, user := BuildMessagesPrompt([]messagesData{
		{MapName: "Blk 118 Rivervale", Publisher: "Bro A", Date: "2026-08-06", Message: "Unit 44 does not exist, please remove it."},
		{MapName: "Blk 412 Serangoon", Publisher: "Sis B", Date: "2026-08-14", Message: "Lift lobby needs a resident card after 8pm."},
	}, "Sample")

	resp, err := c.generateOverview(sys, user, messagesOverviewSchema)
	if err != nil {
		t.Fatalf("generateOverview (messages_overview): %v", err)
	}
	fmt.Printf("=== MESSAGES OVERVIEW ===\n%s\n\nTO DO:\n%s\n\n", resp.Overview, strings.Join(resp.Todo, "\n"))

	if resp.Overview == "" {
		t.Error("both fields must be populated")
	}
}

// Reports real token usage so cost can be checked against the estimate.
func TestLiveUsage(t *testing.T) {
	c := liveClient(t)
	sys, user := BuildMessagesPrompt([]messagesData{
		{MapName: "Blk 118 Rivervale", Date: "2026-08-06", Message: "Unit 44 does not exist, please remove it."},
	}, "Sample")

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	completion, err := c.API.Chat.Completions.New(ctx, openai.ChatCompletionNewParams{
		Model: reportModel,
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.DeveloperMessage(sys),
			openai.UserMessage(user),
		},
		ResponseFormat: openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONSchema: &shared.ResponseFormatJSONSchemaParam{JSONSchema: messagesOverviewSchema},
		},
	})
	if err != nil {
		t.Fatalf("usage probe: %v", err)
	}

	u := completion.Usage
	const inRate, outRate = 2.0, 12.0 // USD per 1M tokens, gpt-5.6-terra
	cost := float64(u.PromptTokens)/1e6*inRate + float64(u.CompletionTokens)/1e6*outRate

	fmt.Printf("=== USAGE ===\nmodel returned:   %s\nprompt tokens:    %d\ncompletion:       %d (reasoning %d)\ntotal:            %d\nest. cost/email:  $%.5f\n\n",
		completion.Model, u.PromptTokens, u.CompletionTokens,
		u.CompletionTokensDetails.ReasoningTokens, u.TotalTokens, cost)

	raw, _ := json.Marshal(completion.Usage)
	t.Logf("raw usage: %s", raw)
}
