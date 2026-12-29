package main

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/bwmarrin/discordgo"
)

func slashCommands() []*discordgo.ApplicationCommand {
	return []*discordgo.ApplicationCommand{
		{
			Name:        "start",
			Description: "Greet the bot",
		},
		{
			Name:        "help",
			Description: "Show help",
		},
		{
			Name:        "ping",
			Description: "Check whether the bot is alive",
		},
		{
			Name:        "chat-id",
			Description: "Show this channel ID",
		},
		{
			Name:        "reset",
			Description: "Clear the session history for this channel",
		},
		{
			Name:        "model-providers",
			Description: "List configured model providers",
		},
		{
			Name:        "approve",
			Description: "Approve a pending tool request",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "request-id",
					Description: "Approval request ID",
					Required:    true,
				},
			},
		},
		{
			Name:        "reject",
			Description: "Reject a pending tool request",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "request-id",
					Description: "Approval request ID",
					Required:    true,
				},
			},
		},
	}
}

func (dp *DiscordPlugin) OnInteractionCreate(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i == nil || i.Interaction == nil {
		return
	}

	switch i.Type {
	case discordgo.InteractionApplicationCommand:
		data, ok := i.Data.(discordgo.ApplicationCommandInteractionData)
		if !ok {
			return
		}
		dp.handleApplicationCommand(i, data)

	case discordgo.InteractionMessageComponent:
		data, ok := i.Data.(discordgo.MessageComponentInteractionData)
		if !ok {
			return
		}
		dp.handleComponentInteraction(i, data)
	}
}

func (dp *DiscordPlugin) handleApplicationCommand(i *discordgo.InteractionCreate, data discordgo.ApplicationCommandInteractionData) {
	switch data.Name {
	case "start":
		dp.respondInteraction(i.Interaction, "Hello! I'm your Nagare bot. How can I assist you today?", true)

	case "help":
		dp.respondInteraction(i.Interaction, "Send me a message and I'll process it for you. Use /reset to clear this channel's session and /chat-id to show this channel ID.", true)

	case "ping":
		dp.respondInteraction(i.Interaction, "Pong!", true)

	case "chat-id":
		dp.respondInteraction(i.Interaction, "This channel ID is: "+i.ChannelID, true)

	case "reset":
		if !dp.authorizeInteraction(i.Interaction) {
			return
		}
		if err := dp.deferInteraction(i.Interaction); err != nil {
			dp.logger().Error("failed to acknowledge discord interaction", "error", err)
			return
		}
		if err := dp.resetChatChannel(context.Background(), i.ChannelID); err != nil {
			dp.logger().Error("failed to reset chat channel", "channelID", i.ChannelID, "error", err)
			dp.followupEphemeral(i.Interaction, "Oops! Error while resetting chat channel")
			return
		}
		dp.clearChannel(i.ChannelID)
		dp.followupEphemeral(i.Interaction, "Chat channel has been reset.")

	case "model-providers":
		if !dp.authorizeInteraction(i.Interaction) {
			return
		}
		if err := dp.deferInteraction(i.Interaction); err != nil {
			dp.logger().Error("failed to acknowledge discord interaction", "error", err)
			return
		}
		providers, err := dp.listModelProviders(context.Background())
		if err != nil {
			dp.logger().Error("failed to get list model provider", "channelID", i.ChannelID, "error", err)
			dp.followupEphemeral(i.Interaction, "Oops! Error while getting list model providers")
			return
		}

		var msg strings.Builder
		msg.WriteString("Model providers:\n")
		ids := make([]string, 0, len(providers))
		for id := range providers {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for index, id := range ids {
			fmt.Fprintf(&msg, "%d: %s (ID: `%s`)\n", index, providers[id], id)
		}
		dp.followupEphemeral(i.Interaction, msg.String())

	case "approve":
		dp.handleApprovalSlash(i, data, true)

	case "reject":
		dp.handleApprovalSlash(i, data, false)

	default:
		dp.respondInteraction(i.Interaction, "Unknown command.", true)
	}
}

func (dp *DiscordPlugin) handleApprovalSlash(i *discordgo.InteractionCreate, data discordgo.ApplicationCommandInteractionData, accept bool) {
	option := data.GetOption("request-id")
	if option == nil {
		dp.respondInteraction(i.Interaction, "Usage: /approve <request-id> or /reject <request-id>", true)
		return
	}
	requestID, _ := option.Value.(string)
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		dp.respondInteraction(i.Interaction, "Usage: /approve <request-id> or /reject <request-id>", true)
		return
	}
	if !dp.authorizeInteraction(i.Interaction) {
		return
	}
	if err := dp.deferInteraction(i.Interaction); err != nil {
		dp.logger().Error("failed to acknowledge discord interaction", "error", err)
		return
	}

	approval, ok := dp.getPendingApproval(requestID, i.ChannelID)
	if !ok {
		dp.followupEphemeral(i.Interaction, "That approval request is no longer pending.")
		return
	}
	if err := dp.submitToolApproval(context.Background(), approval.channelID, requestID, accept); err != nil {
		dp.logger().Error("failed to submit tool approval", "requestID", requestID, "error", err)
		dp.followupEphemeral(i.Interaction, "Could not submit your decision. Please try again.")
		return
	}

	dp.clearPendingApproval(requestID)
	dp.editApprovalMessage(approval.channelID, approval.messageID, formatApprovalResult(approval.prompt, accept))
	if accept {
		dp.followupEphemeral(i.Interaction, "Tool execution approved.")
	} else {
		dp.followupEphemeral(i.Interaction, "Tool execution rejected.")
	}
}

func (dp *DiscordPlugin) handleComponentInteraction(i *discordgo.InteractionCreate, data discordgo.MessageComponentInteractionData) {
	requestID, accept, ok := parseApprovalCustomID(data.CustomID)
	if !ok {
		dp.respondInteraction(i.Interaction, "Invalid action.", true)
		return
	}

	approval, ok := dp.getPendingApproval(requestID, i.ChannelID)
	if !ok {
		dp.respondInteraction(i.Interaction, "That approval request is no longer pending.", true)
		return
	}
	if !dp.isEnabled() {
		dp.respondInteraction(i.Interaction, "Discord gateway is disabled.", true)
		return
	}
	if err := dp.deferComponentInteraction(i.Interaction); err != nil {
		dp.logger().Error("failed to acknowledge discord interaction", "error", err)
		return
	}

	if err := dp.submitToolApproval(context.Background(), approval.channelID, requestID, accept); err != nil {
		dp.logger().Error("failed to submit tool approval via button", "requestID", requestID, "error", err)
		dp.followupEphemeral(i.Interaction, "Could not submit your decision. Please try again.")
		return
	}

	dp.clearPendingApproval(requestID)
	dp.editApprovalMessage(approval.channelID, approval.messageID, formatApprovalResult(approval.prompt, accept))
}

func approvalComponents(requestID string) []discordgo.MessageComponent {
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.Button{
					Label:    "Approve",
					Style:    discordgo.SuccessButton,
					CustomID: "approve:" + requestID,
				},
				discordgo.Button{
					Label:    "Reject",
					Style:    discordgo.DangerButton,
					CustomID: "reject:" + requestID,
				},
			},
		},
	}
}

func parseApprovalCustomID(customID string) (requestID string, accept bool, ok bool) {
	action, id, found := strings.Cut(customID, ":")
	if !found || id == "" {
		return "", false, false
	}
	switch action {
	case "approve":
		return id, true, true
	case "reject":
		return id, false, true
	default:
		return "", false, false
	}
}

func interactionUserID(i *discordgo.Interaction) string {
	if i == nil {
		return ""
	}
	if i.Member != nil && i.Member.User != nil {
		return i.Member.User.ID
	}
	if i.User != nil {
		return i.User.ID
	}
	return ""
}

func (dp *DiscordPlugin) authorizeInteraction(i *discordgo.Interaction) bool {
	if !dp.isEnabled() {
		dp.respondInteraction(i, "Discord gateway is disabled.", true)
		return false
	}
	if !dp.isAllowedMessage(interactionUserID(i), i.GuildID, i.ChannelID) {
		dp.respondInteraction(i, "You are not allowed to use this command.", true)
		return false
	}
	return true
}

func (dp *DiscordPlugin) respondInteraction(i *discordgo.Interaction, content string, ephemeral bool) {
	if dp.api == nil || i == nil {
		return
	}
	data := &discordgo.InteractionResponseData{
		Content: truncateUTF16(content, discordMaxMessageLength),
	}
	if ephemeral {
		data.Flags = discordgo.MessageFlagsEphemeral
	}
	if err := dp.api.InteractionRespond(i, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: data,
	}); err != nil {
		dp.logger().Error("failed to respond to discord interaction", "error", err)
	}
}

func (dp *DiscordPlugin) deferInteraction(i *discordgo.Interaction) error {
	if dp.api == nil || i == nil {
		return fmt.Errorf("discord API is not configured")
	}
	return dp.api.InteractionRespond(i, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
	})
}

func (dp *DiscordPlugin) deferComponentInteraction(i *discordgo.Interaction) error {
	if dp.api == nil || i == nil {
		return fmt.Errorf("discord API is not configured")
	}
	return dp.api.InteractionRespond(i, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredMessageUpdate,
	})
}

func (dp *DiscordPlugin) followupEphemeral(i *discordgo.Interaction, content string) {
	if dp.api == nil || i == nil || strings.TrimSpace(content) == "" {
		return
	}
	for _, chunk := range splitMessage(content, discordMaxMessageLength) {
		_, err := dp.api.FollowupMessageCreate(i, true, &discordgo.WebhookParams{
			Content:         chunk,
			AllowedMentions: noMentions(),
			Flags:           discordgo.MessageFlagsEphemeral,
		})
		if err != nil {
			dp.logger().Error("failed to send discord interaction followup", "error", err)
			return
		}
	}
}
