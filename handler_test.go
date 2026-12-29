package main

import (
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestDiscordHandlerChunkParsing(t *testing.T) {
	dp, api := newTestPlugin()

	dp.OnReceivedChatMessage("chan-1", `{invalid_chunk`)

	validChunk := `{"type":"text","role":"agent","content":"Hello world"}`
	dp.OnReceivedChatMessage("chan-1", validChunk)
	buf := dp.getOrCreateBuffer("chan-1")
	if buf.String() != "Hello world" {
		t.Fatalf("expected buffered content 'Hello world', got %q", buf.String())
	}

	dp.OnReceivedChatMessage("chan-1", `{"type":"text","role":"user","content":"my own message"}`)
	if buf.String() != "Hello world" {
		t.Fatalf("expected buffered content to stay 'Hello world', got %q", buf.String())
	}

	dp.OnReceivedChatMessage("chan-1", `{"type":"AgentEnded","is_success":true}`)
	if len(api.sent) != 1 || api.sent[0].Content != "Hello world" {
		t.Fatalf("expected buffered content to be sent on AgentEnded, got %+v", api.sent)
	}
	if dp.getOrCreateBuffer("chan-1").String() != "" {
		t.Fatalf("expected buffer to be cleared after AgentEnded")
	}
}

func TestDiscordHandlerApprovalRequest(t *testing.T) {
	dp, api := newTestPlugin()
	api.nextMessageID = "msg-42"

	chunk := `{"type":"HumanApprovalRequest","request_id":"req-1","prompt":"Run rm -rf?"}`
	dp.OnReceivedChatMessage("chan-1", chunk)

	if len(api.sent) != 1 {
		t.Fatalf("expected 1 approval message, got %d", len(api.sent))
	}
	msg := api.sent[0]
	if !strings.Contains(msg.Content, "Approval required") || !strings.Contains(msg.Content, "Run rm -rf?") {
		t.Fatalf("unexpected approval message content: %q", msg.Content)
	}
	if len(msg.Components) != 1 {
		t.Fatalf("expected 1 component row, got %d", len(msg.Components))
	}
	row, ok := msg.Components[0].(discordgo.ActionsRow)
	if !ok {
		t.Fatalf("expected ActionsRow, got %T", msg.Components[0])
	}
	if len(row.Components) != 2 {
		t.Fatalf("expected 2 buttons, got %d", len(row.Components))
	}
	approve, ok := row.Components[0].(discordgo.Button)
	if !ok || approve.CustomID != "approve:req-1" || approve.Label != "Approve" {
		t.Fatalf("unexpected approve button: %+v", row.Components[0])
	}
	reject, ok := row.Components[1].(discordgo.Button)
	if !ok || reject.CustomID != "reject:req-1" || reject.Label != "Reject" {
		t.Fatalf("unexpected reject button: %+v", row.Components[1])
	}

	approval, ok := dp.getPendingApproval("req-1", "chan-1")
	if !ok {
		t.Fatalf("expected pending approval for chan-1")
	}
	if approval.messageID != "msg-42" || approval.prompt != "Run rm -rf?" {
		t.Fatalf("unexpected pending approval: %+v", approval)
	}
	if _, ok := dp.getPendingApproval("req-1", "chan-2"); ok {
		t.Fatalf("expected pending approval to be scoped to chan-1")
	}
}

func TestDiscordHandlerErrorChunk(t *testing.T) {
	dp, api := newTestPlugin()

	dp.OnReceivedChatMessage("chan-1", `{"type":"AgentInvocationError","error":"model failed"}`)
	if len(api.sent) != 1 || api.sent[0].Content != "model failed" {
		t.Fatalf("expected error message to be sent, got %+v", api.sent)
	}
}

func TestFormatApprovalMessageKeepsSuffix(t *testing.T) {
	prompt := strings.Repeat("x", discordMaxMessageLength+100)

	request := formatApprovalPrompt(prompt)
	if utf16Length(request) > discordMaxMessageLength {
		t.Fatalf("approval prompt exceeds Discord limit: %d", utf16Length(request))
	}
	if !strings.HasSuffix(request, "Do you allow this tool execution?") {
		t.Fatalf("approval prompt lost its suffix")
	}

	result := formatApprovalResult(prompt, true)
	if utf16Length(result) > discordMaxMessageLength {
		t.Fatalf("approval result exceeds Discord limit: %d", utf16Length(result))
	}
	if !strings.HasSuffix(result, "Result: Approved.") {
		t.Fatalf("approval result lost its suffix: %q", result[len(result)-40:])
	}
}
