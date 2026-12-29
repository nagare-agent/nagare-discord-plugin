package main

import (
	"context"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestParseApprovalCustomID(t *testing.T) {
	tests := []struct {
		customID    string
		wantRequest string
		wantAccept  bool
		wantOK      bool
	}{
		{customID: "approve:req-1", wantRequest: "req-1", wantAccept: true, wantOK: true},
		{customID: "reject:req-2", wantRequest: "req-2", wantAccept: false, wantOK: true},
		{customID: "approve", wantOK: false},
		{customID: "unknown:req-1", wantOK: false},
		{customID: "approve:", wantOK: false},
	}

	for _, tt := range tests {
		requestID, accept, ok := parseApprovalCustomID(tt.customID)
		if requestID != tt.wantRequest || accept != tt.wantAccept || ok != tt.wantOK {
			t.Errorf("parseApprovalCustomID(%q) = (%q, %v, %v), want (%q, %v, %v)",
				tt.customID, requestID, accept, ok, tt.wantRequest, tt.wantAccept, tt.wantOK)
		}
	}
}

func TestApprovalComponents(t *testing.T) {
	components := approvalComponents("req-1")
	if len(components) != 1 {
		t.Fatalf("expected 1 row, got %d", len(components))
	}
	row, ok := components[0].(discordgo.ActionsRow)
	if !ok {
		t.Fatalf("expected ActionsRow, got %T", components[0])
	}
	if len(row.Components) != 2 {
		t.Fatalf("expected 2 buttons, got %d", len(row.Components))
	}
	approve, _ := row.Components[0].(discordgo.Button)
	reject, _ := row.Components[1].(discordgo.Button)
	if approve.CustomID != "approve:req-1" || approve.Style != discordgo.SuccessButton {
		t.Errorf("unexpected approve button: %+v", approve)
	}
	if reject.CustomID != "reject:req-1" || reject.Style != discordgo.DangerButton {
		t.Errorf("unexpected reject button: %+v", reject)
	}
}

func TestComponentInteractionInvalidAndMissingPending(t *testing.T) {
	dp, api := newTestPlugin()
	interaction := &discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{ID: "i1", ChannelID: "chan-1", Token: "tok"},
	}

	dp.handleComponentInteraction(interaction, discordgo.MessageComponentInteractionData{CustomID: "nope"})
	if len(api.responses) != 1 {
		t.Fatalf("expected 1 response, got %d", len(api.responses))
	}
	if api.responses[0].Data.Content != "Invalid action." {
		t.Fatalf("unexpected response content: %q", api.responses[0].Data.Content)
	}
	if api.responses[0].Data.Flags != discordgo.MessageFlagsEphemeral {
		t.Fatalf("expected ephemeral response")
	}

	dp.handleComponentInteraction(interaction, discordgo.MessageComponentInteractionData{CustomID: "approve:req-x"})
	if len(api.responses) != 2 {
		t.Fatalf("expected 2 responses, got %d", len(api.responses))
	}
	if api.responses[1].Data.Content != "That approval request is no longer pending." {
		t.Fatalf("unexpected response content: %q", api.responses[1].Data.Content)
	}
}

func TestComponentInteractionApprovalFlow(t *testing.T) {
	for _, tt := range []struct {
		name     string
		customID string
		accept   bool
		result   string
	}{
		{name: "approve", customID: "approve:req-1", accept: true, result: "Result: Approved."},
		{name: "reject", customID: "reject:req-1", accept: false, result: "Result: Rejected."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dp, api := newTestPlugin()
			dp.setPendingApproval("req-1", "chan-1", "msg-1", "Run command?")

			var (
				submittedChannel string
				submittedRequest string
				submittedAccept  bool
				submitCalls      int
			)
			dp.approvalSubmitter = func(_ context.Context, channelID, requestID string, accept bool) error {
				submitCalls++
				submittedChannel = channelID
				submittedRequest = requestID
				submittedAccept = accept
				return nil
			}

			interaction := &discordgo.InteractionCreate{
				Interaction: &discordgo.Interaction{ID: "i1", ChannelID: "chan-1", Token: "tok"},
			}
			dp.handleComponentInteraction(interaction, discordgo.MessageComponentInteractionData{CustomID: tt.customID})

			if submitCalls != 1 || submittedChannel != "chan-1" || submittedRequest != "req-1" || submittedAccept != tt.accept {
				t.Fatalf("unexpected submit call: calls=%d channel=%q request=%q accept=%v",
					submitCalls, submittedChannel, submittedRequest, submittedAccept)
			}
			if len(api.responses) != 1 || api.responses[0].Type != discordgo.InteractionResponseDeferredMessageUpdate {
				t.Fatalf("expected deferred message update response, got %+v", api.responses)
			}
			if len(api.edits) != 1 {
				t.Fatalf("expected approval message edit, got %d", len(api.edits))
			}
			edit := api.edits[0]
			if edit.Content == nil || !strings.Contains(*edit.Content, tt.result) {
				t.Fatalf("unexpected edited content: %+v", edit.Content)
			}
			if edit.Components == nil || len(*edit.Components) != 0 {
				t.Fatalf("expected approval buttons removed")
			}
			if _, ok := dp.getPendingApproval("req-1", "chan-1"); ok {
				t.Fatalf("expected pending approval to be cleared")
			}
		})
	}
}

func TestSlashCommandPingAndChatID(t *testing.T) {
	dp, api := newTestPlugin()
	interaction := &discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{ID: "i1", ChannelID: "chan-1", Token: "tok"},
	}

	dp.handleApplicationCommand(interaction, discordgo.ApplicationCommandInteractionData{Name: "ping"})
	if len(api.responses) != 1 || api.responses[0].Data.Content != "Pong!" {
		t.Fatalf("unexpected ping response: %+v", api.responses)
	}

	dp.handleApplicationCommand(interaction, discordgo.ApplicationCommandInteractionData{Name: "chat-id"})
	if len(api.responses) != 2 || api.responses[1].Data.Content != "This channel ID is: chan-1" {
		t.Fatalf("unexpected chat-id response: %+v", api.responses)
	}
}

func TestSlashCommandResetUnauthorized(t *testing.T) {
	dp, api := newTestPlugin()
	dp.applyConfig(discordConfig{AllowedUserIDs: []string{"allowed-user"}})

	interaction := &discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{
			ID:        "i1",
			ChannelID: "chan-1",
			Token:     "tok",
			Member:    &discordgo.Member{User: &discordgo.User{ID: "other-user"}},
		},
	}
	dp.handleApplicationCommand(interaction, discordgo.ApplicationCommandInteractionData{Name: "reset"})

	if len(api.responses) != 1 || api.responses[0].Data.Content != "You are not allowed to use this command." {
		t.Fatalf("unexpected unauthorized response: %+v", api.responses)
	}
	if len(api.followups) != 0 {
		t.Fatalf("expected no followup for unauthorized command")
	}
}

func TestSlashCommandApprovalFlow(t *testing.T) {
	dp, api := newTestPlugin()
	dp.setPendingApproval("req-1", "chan-1", "msg-1", "Run command?")
	dp.approvalSubmitter = func(_ context.Context, channelID, requestID string, accept bool) error {
		if channelID != "chan-1" || requestID != "req-1" || !accept {
			t.Fatalf("unexpected approval submission: channel=%q request=%q accept=%v", channelID, requestID, accept)
		}
		return nil
	}

	interaction := &discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{
			ID:        "i1",
			ChannelID: "chan-1",
			Token:     "tok",
			User:      &discordgo.User{ID: "user-1"},
		},
	}
	data := discordgo.ApplicationCommandInteractionData{
		Name: "approve",
		Options: []*discordgo.ApplicationCommandInteractionDataOption{
			{Name: "request-id", Type: discordgo.ApplicationCommandOptionString, Value: "req-1"},
		},
	}
	dp.handleApplicationCommand(interaction, data)

	if len(api.responses) != 1 || api.responses[0].Type != discordgo.InteractionResponseDeferredChannelMessageWithSource {
		t.Fatalf("expected deferred response, got %+v", api.responses)
	}
	if len(api.followups) != 1 || api.followups[0].Content != "Tool execution approved." {
		t.Fatalf("unexpected followup: %+v", api.followups)
	}
	if len(api.edits) != 1 || api.edits[0].Content == nil || !strings.Contains(*api.edits[0].Content, "Result: Approved.") {
		t.Fatalf("expected approval message edit, got %+v", api.edits)
	}
	if _, ok := dp.getPendingApproval("req-1", "chan-1"); ok {
		t.Fatalf("expected pending approval to be cleared")
	}
}

func TestRegisterCommands(t *testing.T) {
	dp, api := newTestPlugin()
	dp.setApplicationID("app-1")

	if err := dp.registerCommands(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(api.commands) != 8 {
		t.Fatalf("expected 8 slash commands, got %d", len(api.commands))
	}
	names := make(map[string]bool, len(api.commands))
	for _, cmd := range api.commands {
		names[cmd.Name] = true
	}
	for _, want := range []string{"start", "help", "ping", "chat-id", "reset", "model-providers", "approve", "reject"} {
		if !names[want] {
			t.Errorf("missing slash command %q", want)
		}
	}
}
