package main

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/bwmarrin/discordgo"
	"github.com/nagare-agent/nagare/v2/pkgs/message"
)

func (dp *DiscordPlugin) OnMessageCreate(s *discordgo.Session, m *discordgo.MessageCreate) {
	if m == nil || m.Message == nil {
		return
	}
	msg, ok := dp.prepareIncomingMessage(m.Message)
	if !ok {
		return
	}
	dp.enqueueMessage(msg)
}

func (dp *DiscordPlugin) prepareIncomingMessage(msg *discordgo.Message) (queuedMessage, bool) {
	if msg == nil || msg.Author == nil {
		return queuedMessage{}, false
	}

	botID := dp.getBotUserID()
	if msg.Author.Bot || msg.WebhookID != "" || (botID != "" && msg.Author.ID == botID) {
		return queuedMessage{}, false
	}

	switch msg.Type {
	case discordgo.MessageTypeDefault, discordgo.MessageTypeReply, discordgo.MessageTypeThreadStarterMessage:
	default:
		return queuedMessage{}, false
	}

	if !dp.isEnabled() {
		return queuedMessage{}, false
	}
	if !dp.isAllowedMessage(msg.Author.ID, msg.GuildID, msg.ChannelID) {
		return queuedMessage{}, false
	}

	if msg.GuildID != "" && dp.shouldRequireMention() {
		if !mentionsBot(msg, botID) && !repliesToBot(msg, botID) {
			return queuedMessage{}, false
		}
	}

	content := strings.TrimSpace(stripBotMention(msg.Content, botID))
	if content == "" {
		return queuedMessage{}, false
	}

	return queuedMessage{
		ChannelID: msg.ChannelID,
		Content:   content,
	}, true
}

func mentionsBot(msg *discordgo.Message, botID string) bool {
	if msg == nil || botID == "" {
		return false
	}
	for _, user := range msg.Mentions {
		if user != nil && user.ID == botID {
			return true
		}
	}
	return strings.Contains(msg.Content, "<@"+botID+">") || strings.Contains(msg.Content, "<@!"+botID+">")
}

func repliesToBot(msg *discordgo.Message, botID string) bool {
	if msg == nil || botID == "" || msg.ReferencedMessage == nil || msg.ReferencedMessage.Author == nil {
		return false
	}
	return msg.ReferencedMessage.Author.ID == botID
}

func stripBotMention(content, botID string) string {
	if botID == "" {
		return content
	}
	replacer := strings.NewReplacer(
		"<@!"+botID+">", " ",
		"<@"+botID+">", " ",
	)
	return replacer.Replace(content)
}

func (dp *DiscordPlugin) OnReceivedChatMessage(channelID, chunk string) {
	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal([]byte(chunk), &head); err != nil {
		return
	}

	switch head.Type {
	case string(message.HumanApprovalRequest):
		var approval message.HumanApprovalRequestMessage
		if err := json.Unmarshal([]byte(chunk), &approval); err != nil {
			return
		}
		if err := dp.sendApprovalRequest(channelID, approval.RequestID, approval.Prompt); err != nil {
			dp.logger().Error("failed to send approval request", "requestID", approval.RequestID, "channelID", channelID, "error", err)
		}

	case string(message.Text):
		var textMsg message.TextMessage
		if err := json.Unmarshal([]byte(chunk), &textMsg); err != nil {
			return
		}
		if textMsg.Role != message.Agent {
			return
		}
		buf := dp.getOrCreateBuffer(channelID)
		buf.Append(textMsg.Content)

	case string(message.AgentInvocationError), string(message.ResponseFailed):
		var errMsg struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal([]byte(chunk), &errMsg); err != nil {
			return
		}
		dp.logger().Error("agent error message received", "channelID", channelID, "error", errMsg.Error)
		_ = dp.sendTextMessage(context.Background(), channelID, errMsg.Error)
		dp.finishProcessing(channelID)

	case string(message.AgentEnded):
		var ended message.AgentEndedMessage
		if err := json.Unmarshal([]byte(chunk), &ended); err != nil {
			return
		}
		if ended.IsSuccess {
			buf := dp.getOrCreateBuffer(channelID)
			_ = dp.sendTextMessage(context.Background(), channelID, buf.String())
		} else if ended.Error != "" {
			_ = dp.sendTextMessage(context.Background(), channelID, ended.Error)
		}
		dp.finishProcessing(channelID)
	}
}

func formatApprovalPrompt(prompt string) string {
	return formatApprovalMessage(prompt, "\n\nDo you allow this tool execution?")
}

func formatApprovalResult(prompt string, accept bool) string {
	if accept {
		return formatApprovalMessage(prompt, "\n\nResult: Approved.")
	}
	return formatApprovalMessage(prompt, "\n\nResult: Rejected.")
}

func formatApprovalMessage(prompt, suffix string) string {
	const header = "Approval required"

	trimmed := strings.TrimSpace(prompt)
	if trimmed != "" {
		available := discordMaxMessageLength - utf16Length(header) - utf16Length(suffix) - 2
		if available <= 0 {
			trimmed = ""
		} else {
			trimmed = truncateUTF16(trimmed, available)
		}
	}

	var b strings.Builder
	b.WriteString(header)
	if trimmed != "" {
		b.WriteString("\n\n")
		b.WriteString(trimmed)
	}
	b.WriteString(suffix)
	return b.String()
}
