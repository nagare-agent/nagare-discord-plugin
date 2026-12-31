package main

import (
	"context"
	"errors"
	"strings"

	"github.com/bwmarrin/discordgo"
)

type queuedMessage struct {
	ChannelID string
	Content   string
}

func (dp *DiscordPlugin) enqueueMessage(msg queuedMessage) {
	channelID := msg.ChannelID

	dp.logger().Info("enqueueMessage", "channelID", channelID)
	dp.mu.Lock()
	dp.resetIdleTimer(channelID)
	dp.queues[channelID] = append(dp.queues[channelID], msg)

	if !dp.isProcessing[channelID] {
		dp.isProcessing[channelID] = true
		dp.logger().Info("processing", "channelID", channelID)
		go dp.processQueue(context.Background(), channelID)
	}
	dp.mu.Unlock()
}

func (dp *DiscordPlugin) processQueue(ctx context.Context, channelID string) {
	for {
		dp.mu.Lock()
		q := dp.queues[channelID]
		if len(q) == 0 {
			dp.isProcessing[channelID] = false
			dp.mu.Unlock()
			return
		}

		msg := q[0]
		dp.queues[channelID] = q[1:]
		dp.mu.Unlock()

		dp.handleSingleMessage(ctx, msg)
	}
}

func (dp *DiscordPlugin) handleSingleMessage(ctx context.Context, msg queuedMessage) {
	channelID := msg.ChannelID

	if !dp.isEnabled() {
		dp.logger().Info("message ignored: gateway disabled", "channelID", channelID)
		dp.finishProcessing(channelID)
		return
	}

	if !dp.hasChannel(channelID) {
		if err := dp.prepareChatChannel(ctx, channelID, dp.resolveChannelName(channelID)); err != nil {
			dp.logger().Error("failed to prepare chat channel", "channelID", channelID, "error", err)
			_ = dp.sendTextMessage(ctx, channelID, "Oops! Error while preparing chat channel")
			dp.finishProcessing(channelID)
			return
		}
		dp.setChannel(channelID)
	}

	if err := dp.sendChatMessage(ctx, channelID, msg.Content); err != nil {
		dp.logger().Error("failed to send chat message", "channelID", channelID, "error", err)
		_ = dp.sendTextMessage(ctx, channelID, "Oops! Error while sending messages")
		dp.finishProcessing(channelID)
		return
	}
}

func (dp *DiscordPlugin) resolveChannelName(channelID string) string {
	if dp.api == nil || channelID == "" {
		return ""
	}
	channel, err := dp.api.Channel(channelID)
	if err != nil {
		dp.logger().Warn("failed to resolve discord channel name", "channelID", channelID, "error", err)
		return ""
	}

	channelName := discordChannelName(channel)
	if channelName == "" {
		return ""
	}
	if channel.GuildID == "" {
		return channelName
	}

	guild, err := dp.api.Guild(channel.GuildID)
	if err != nil {
		dp.logger().Warn("failed to resolve discord guild name", "channelID", channelID, "guildID", channel.GuildID, "error", err)
		return channelName
	}
	if guild == nil {
		return channelName
	}
	guildName := strings.TrimSpace(guild.Name)
	if guildName == "" {
		return channelName
	}
	return guildName + " / #" + strings.TrimPrefix(channelName, "#")
}

func discordChannelName(channel *discordgo.Channel) string {
	if channel == nil {
		return ""
	}
	if name := strings.TrimSpace(channel.Name); name != "" {
		return name
	}

	names := make([]string, 0, len(channel.Recipients))
	for _, recipient := range channel.Recipients {
		if recipient == nil {
			continue
		}
		name := strings.TrimSpace(recipient.GlobalName)
		if name == "" {
			name = strings.TrimSpace(recipient.Username)
		}
		if name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

func (dp *DiscordPlugin) prepareChatChannel(ctx context.Context, channelID, channelName string) error {
	if dp.pluginClient == nil {
		return errors.New("plugin client is not configured")
	}
	return dp.pluginClient.PrepareChatChannel(ctx, channelID, channelName)
}

func (dp *DiscordPlugin) sendChatMessage(ctx context.Context, channelID, text string) error {
	if dp.pluginClient == nil {
		return errors.New("plugin client is not configured")
	}
	return dp.pluginClient.SendChatMessage(ctx, channelID, text)
}
