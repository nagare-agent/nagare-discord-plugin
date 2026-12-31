package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	contracts "github.com/nagare-agent/nagare/v2/pkgs/plugin/contracts"
	sdk "github.com/nagare-agent/nagare/v2/pkgs/plugin/sdk"
)

const gatewayRetryDelay = 15 * time.Second

// discardLogger is used when the plugin client is not wired up, so unit tests
// can construct a DiscordPlugin without a logger.
var discardLogger = slog.New(slog.NewTextHandler(io.Discard, nil))

type discordAPI interface {
	Channel(channelID string, options ...discordgo.RequestOption) (*discordgo.Channel, error)
	Guild(guildID string, options ...discordgo.RequestOption) (*discordgo.Guild, error)
	ChannelMessageSendComplex(channelID string, data *discordgo.MessageSend, options ...discordgo.RequestOption) (*discordgo.Message, error)
	ChannelMessageEditComplex(m *discordgo.MessageEdit, options ...discordgo.RequestOption) (*discordgo.Message, error)
	InteractionRespond(interaction *discordgo.Interaction, resp *discordgo.InteractionResponse, options ...discordgo.RequestOption) error
	FollowupMessageCreate(interaction *discordgo.Interaction, wait bool, data *discordgo.WebhookParams, options ...discordgo.RequestOption) (*discordgo.Message, error)
	ApplicationCommandBulkOverwrite(appID string, guildID string, commands []*discordgo.ApplicationCommand, options ...discordgo.RequestOption) ([]*discordgo.ApplicationCommand, error)
}

// logger returns the plugin logger, falling back to a no-op logger when the
// plugin client is missing.
func (dp *DiscordPlugin) logger() *slog.Logger {
	if dp.pluginClient != nil && dp.pluginClient.Logger != nil {
		return dp.pluginClient.Logger
	}
	return discardLogger
}

type DiscordPlugin struct {
	mu           sync.Mutex
	session      *discordgo.Session
	api          discordAPI
	pluginClient *sdk.PluginClient
	channels     map[string]struct{}
	idleTimers   map[string]*time.Timer

	queues         map[string][]queuedMessage
	isProcessing   map[string]bool
	messageBuffers sync.Map
	approvals      map[string]pendingToolApproval

	cfgMu             sync.RWMutex
	allowedGuildIDs   map[string]struct{}
	allowedChannelIDs map[string]struct{}
	allowedUserIDs    map[string]struct{}
	requireMention    bool
	enabled           bool

	identityMu    sync.RWMutex
	botUserID     string
	applicationID string

	gatewayMu      sync.Mutex
	gatewayRunning bool
	gatewayStop    chan struct{}

	approvalSubmitter func(ctx context.Context, channelID, requestID string, accept bool) error
}

type pendingToolApproval struct {
	channelID string
	messageID string
	prompt    string
}

func NewDiscordPlugin(session *discordgo.Session, pluginClient *sdk.PluginClient) *DiscordPlugin {
	dp := &DiscordPlugin{
		session:        session,
		pluginClient:   pluginClient,
		channels:       make(map[string]struct{}),
		idleTimers:     make(map[string]*time.Timer),
		queues:         make(map[string][]queuedMessage),
		isProcessing:   make(map[string]bool),
		approvals:      make(map[string]pendingToolApproval),
		enabled:        true,
		requireMention: true,
	}
	if session != nil {
		dp.api = session
		session.AddHandler(func(_ *discordgo.Session, r *discordgo.Ready) {
			if r == nil {
				return
			}
			if r.User != nil {
				dp.setBotUserID(r.User.ID)
			}
			if r.Application != nil {
				dp.setApplicationID(r.Application.ID)
			}
		})
		session.AddHandler(dp.OnMessageCreate)
		session.AddHandler(dp.OnInteractionCreate)
	}
	return dp
}

func (dp *DiscordPlugin) Start(ctx context.Context) error {
	if _, err := dp.pluginClient.LoadMetadata(metadata); err != nil {
		return err
	}

	dp.pluginClient.OnReceivedChatMessage = dp.OnReceivedChatMessage
	dp.pluginClient.OnConfigUpdated = dp.handleConfigUpdated
	return dp.pluginClient.Start(
		ctx,
		func() {
			if err := dp.pluginClient.Handshake(ctx); err != nil {
				return
			}
			dp.startGateway()
		},
	)
}

func (dp *DiscordPlugin) applyConfig(cfg discordConfig) {
	dp.cfgMu.Lock()
	defer dp.cfgMu.Unlock()

	dp.enabled = cfg.gatewayEnabled()
	dp.requireMention = cfg.shouldRequireMention()
	dp.allowedGuildIDs = idSet(cfg.AllowedGuildIDs)
	dp.allowedChannelIDs = idSet(cfg.AllowedChannelIDs)
	dp.allowedUserIDs = idSet(cfg.AllowedUserIDs)
}

func idSet(ids []string) map[string]struct{} {
	if len(ids) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		set[id] = struct{}{}
	}
	if len(set) == 0 {
		return nil
	}
	return set
}

func (dp *DiscordPlugin) isEnabled() bool {
	dp.cfgMu.RLock()
	defer dp.cfgMu.RUnlock()
	return dp.enabled
}

func (dp *DiscordPlugin) shouldRequireMention() bool {
	dp.cfgMu.RLock()
	defer dp.cfgMu.RUnlock()
	return dp.requireMention
}

func (dp *DiscordPlugin) isAllowedUser(userID string) bool {
	dp.cfgMu.RLock()
	defer dp.cfgMu.RUnlock()

	if len(dp.allowedUserIDs) == 0 {
		return true
	}
	if userID == "" {
		return false
	}
	_, ok := dp.allowedUserIDs[userID]
	return ok
}

func (dp *DiscordPlugin) isAllowedGuildChannel(guildID, channelID string) bool {
	if guildID == "" {
		return true
	}

	dp.cfgMu.RLock()
	defer dp.cfgMu.RUnlock()

	if len(dp.allowedGuildIDs) > 0 {
		if _, ok := dp.allowedGuildIDs[guildID]; !ok {
			return false
		}
	}
	if len(dp.allowedChannelIDs) > 0 {
		if _, ok := dp.allowedChannelIDs[channelID]; !ok {
			return false
		}
	}
	return true
}

func (dp *DiscordPlugin) isAllowedMessage(userID, guildID, channelID string) bool {
	if !dp.isAllowedUser(userID) {
		return false
	}
	return dp.isAllowedGuildChannel(guildID, channelID)
}

func (dp *DiscordPlugin) setBotUserID(id string) {
	if id == "" {
		return
	}
	dp.identityMu.Lock()
	dp.botUserID = id
	dp.identityMu.Unlock()
}

func (dp *DiscordPlugin) getBotUserID() string {
	dp.identityMu.RLock()
	defer dp.identityMu.RUnlock()
	return dp.botUserID
}

func (dp *DiscordPlugin) setApplicationID(id string) {
	if id == "" {
		return
	}
	dp.identityMu.Lock()
	dp.applicationID = id
	dp.identityMu.Unlock()
}

func (dp *DiscordPlugin) getApplicationID() string {
	dp.identityMu.RLock()
	defer dp.identityMu.RUnlock()
	return dp.applicationID
}

func (dp *DiscordPlugin) handleConfigUpdated(payload contracts.ConfigUpdatedEventPayload) {
	cfg, err := loadDiscordConfig(dp.pluginClient)
	if err != nil {
		dp.logger().Error("reload discord config failed", "error", err)
		return
	}
	dp.applyConfig(cfg)

	if slices.Contains(payload.ChangedKeys, "bot_token") || payload.RestartRequired {
		dp.logger().Warn("discord bot token changed; restart the plugin to apply it")
	}

	if dp.isEnabled() {
		dp.startGateway()
	} else {
		dp.stopGateway()
	}
}

func (dp *DiscordPlugin) startGateway() {
	dp.gatewayMu.Lock()
	if dp.gatewayRunning || dp.session == nil || !dp.isEnabled() {
		dp.gatewayMu.Unlock()
		return
	}
	dp.gatewayRunning = true
	stopCh := make(chan struct{})
	dp.gatewayStop = stopCh
	dp.gatewayMu.Unlock()

	go func() {
		for {
			err := dp.session.Open()
			if err == nil {
				dp.gatewayMu.Lock()
				running := dp.gatewayRunning && dp.gatewayStop == stopCh
				dp.gatewayMu.Unlock()
				if !running {
					_ = dp.session.Close()
					return
				}
				dp.afterGatewayOpen()
				return
			}

			dp.logger().Error("failed to open discord gateway", "error", err)
			timer := time.NewTimer(gatewayRetryDelay)
			select {
			case <-stopCh:
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
}

func (dp *DiscordPlugin) stopGateway() {
	dp.gatewayMu.Lock()
	if !dp.gatewayRunning {
		dp.gatewayMu.Unlock()
		return
	}
	dp.gatewayRunning = false
	if dp.gatewayStop != nil {
		close(dp.gatewayStop)
		dp.gatewayStop = nil
	}
	dp.gatewayMu.Unlock()

	if dp.session != nil {
		_ = dp.session.Close()
	}
}

func (dp *DiscordPlugin) afterGatewayOpen() {
	if dp.session == nil || dp.session.State == nil {
		return
	}
	if dp.session.State.User != nil {
		dp.setBotUserID(dp.session.State.User.ID)
	}
	if dp.session.State.Ready.Application != nil {
		dp.setApplicationID(dp.session.State.Ready.Application.ID)
	}
	if err := dp.registerCommands(); err != nil {
		dp.logger().Error("failed to register discord slash commands", "error", err)
	}
}

func (dp *DiscordPlugin) registerCommands() error {
	if dp.api == nil {
		return errors.New("discord API is not configured")
	}
	appID := dp.getApplicationID()
	if appID == "" {
		return errors.New("discord application id is unavailable")
	}
	_, err := dp.api.ApplicationCommandBulkOverwrite(appID, "", slashCommands())
	return err
}

func noMentions() *discordgo.MessageAllowedMentions {
	return &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}
}

// sendTextMessage sends a text message to a Discord channel, splitting it into
// multiple messages when it exceeds Discord's message length limit.
func (dp *DiscordPlugin) sendTextMessage(ctx context.Context, channelID string, text string) error {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if dp.api == nil {
		return errors.New("discord API is not configured")
	}

	for _, chunk := range splitMessage(text, discordMaxMessageLength) {
		_, err := dp.api.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
			Content:         chunk,
			AllowedMentions: noMentions(),
		})
		if err != nil {
			dp.logger().Error("Error sending message to discord", "channelID", channelID, "error", err)
			return err
		}
	}

	return nil
}

func (dp *DiscordPlugin) sendApprovalRequest(channelID, requestID, prompt string) error {
	if dp.api == nil {
		return errors.New("discord API is not configured")
	}

	sent, err := dp.api.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
		Content:         formatApprovalPrompt(prompt),
		Components:      approvalComponents(requestID),
		AllowedMentions: noMentions(),
	})
	if err != nil {
		return err
	}
	if sent == nil {
		return errors.New("discord returned no message for approval request")
	}

	dp.setPendingApproval(requestID, channelID, sent.ID, prompt)
	return nil
}

func (dp *DiscordPlugin) editApprovalMessage(channelID, messageID, content string) {
	if dp.api == nil || channelID == "" || messageID == "" {
		return
	}

	edit := discordgo.NewMessageEdit(channelID, messageID)
	edit.Content = &content
	empty := []discordgo.MessageComponent{}
	edit.Components = &empty
	edit.AllowedMentions = noMentions()

	if _, err := dp.api.ChannelMessageEditComplex(edit); err != nil {
		dp.logger().Error("failed to update approval message", "channelID", channelID, "messageID", messageID, "error", err)
	}
}

func (dp *DiscordPlugin) resetChatChannel(ctx context.Context, channelID string) error {
	if dp.pluginClient == nil {
		return errors.New("plugin client is not configured")
	}
	return dp.pluginClient.ResetChatChannel(ctx, channelID)
}

func (dp *DiscordPlugin) listModelProviders(ctx context.Context) (map[string]string, error) {
	if dp.pluginClient == nil {
		return nil, errors.New("plugin client is not configured")
	}
	return dp.pluginClient.GetListModelProvider(ctx)
}

func (dp *DiscordPlugin) submitToolApproval(ctx context.Context, channelID, requestID string, accept bool) error {
	if dp.approvalSubmitter != nil {
		return dp.approvalSubmitter(ctx, channelID, requestID, accept)
	}
	if dp.pluginClient == nil {
		return fmt.Errorf("plugin client is not configured")
	}
	return dp.pluginClient.SubmitToolApproval(ctx, channelID, requestID, accept)
}
