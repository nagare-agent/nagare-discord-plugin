package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"

	"github.com/bwmarrin/discordgo"
	sdk "github.com/nagare-agent/nagare/v2/pkgs/plugin/sdk"
)

//go:embed metadata.json
var metadata string

type discordConfig struct {
	BotToken              string   `json:"bot_token"`
	Token                 string   `json:"token"`
	AllowedGuildIDs       []string `json:"allowed_guild_ids"`
	AllowedChannelIDs     []string `json:"allowed_channel_ids"`
	AllowedUserIDs        []string `json:"allowed_user_ids"`
	RequireMentionInGuild *bool    `json:"require_mention_in_guild"`
	Enabled               *bool    `json:"enabled"`
}

func (c discordConfig) gatewayEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

func (c discordConfig) shouldRequireMention() bool {
	return c.RequireMentionInGuild == nil || *c.RequireMentionInGuild
}

// loadDiscordConfig reads the merged config (config.json overlaid with
// secrets.json) through the SDK helper.
func loadDiscordConfig(pluginClient *sdk.PluginClient) (discordConfig, error) {
	values, err := pluginClient.LoadConfig()
	if err != nil {
		return discordConfig{}, err
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return discordConfig{}, err
	}
	var cfg discordConfig
	if err := json.Unmarshal(encoded, &cfg); err != nil {
		return discordConfig{}, err
	}
	return cfg, nil
}

// resolveToken picks the bot token in order: the bot_token secret
// written by the settings UI, the NAGARE_DISCORD_TOKEN env fallback,
// then the legacy "token" key in config.json.
func resolveToken(pluginClient *sdk.PluginClient, cfg discordConfig) string {
	if token, ok := pluginClient.GetSecret("bot_token"); ok && token != "" {
		return token
	}
	if token := os.Getenv("NAGARE_DISCORD_TOKEN"); token != "" {
		return token
	}
	return cfg.Token
}

func main() {
	ctx := context.Background()
	pluginClient := sdk.NewPlugin()

	cfg, err := loadDiscordConfig(pluginClient)
	if err != nil {
		fmt.Println("failed to load discord config:", err)
		os.Exit(1)
	}

	token := resolveToken(pluginClient, cfg)
	if token == "" {
		fmt.Println("discord bot token is not configured: set the Bot Token in plugin settings, NAGARE_DISCORD_TOKEN, or the legacy \"token\" in config.json")
		os.Exit(1)
	}

	session, err := discordgo.New("Bot " + token)
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	session.Identify.Intents = discordgo.IntentGuildMessages |
		discordgo.IntentDirectMessages |
		discordgo.IntentMessageContent

	discordPlugin := NewDiscordPlugin(session, pluginClient)
	discordPlugin.applyConfig(cfg)

	if err := discordPlugin.Start(ctx); err != nil {
		fmt.Println("Plugin start error :", err)
	}
}
