package main

import (
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestApplyConfigDefaultsAndAllowLists(t *testing.T) {
	dp := NewDiscordPlugin(nil, nil)

	dp.applyConfig(discordConfig{})
	if !dp.isEnabled() {
		t.Fatalf("expected gateway enabled by default")
	}
	if !dp.shouldRequireMention() {
		t.Fatalf("expected mention requirement by default")
	}
	if !dp.isAllowedMessage("user-1", "guild-1", "chan-1") {
		t.Fatalf("expected empty allowlists to allow everyone")
	}

	disabled := false
	requireMention := false
	dp.applyConfig(discordConfig{
		AllowedGuildIDs:       []string{"guild-1", " "},
		AllowedChannelIDs:     []string{"chan-1"},
		AllowedUserIDs:        []string{"user-1"},
		RequireMentionInGuild: &requireMention,
		Enabled:               &disabled,
	})
	if dp.isEnabled() {
		t.Fatalf("expected gateway disabled")
	}
	if dp.shouldRequireMention() {
		t.Fatalf("expected mention requirement disabled")
	}
	if !dp.isAllowedMessage("user-1", "guild-1", "chan-1") {
		t.Fatalf("expected configured IDs to be allowed")
	}
	if dp.isAllowedMessage("user-2", "guild-1", "chan-1") {
		t.Fatalf("expected unlisted user to be rejected")
	}
	if dp.isAllowedMessage("user-1", "guild-2", "chan-1") {
		t.Fatalf("expected unlisted guild to be rejected")
	}
	if dp.isAllowedMessage("user-1", "guild-1", "chan-2") {
		t.Fatalf("expected unlisted channel to be rejected")
	}
	if !dp.isAllowedMessage("user-1", "", "dm-1") {
		t.Fatalf("expected DM to ignore guild and channel allowlists")
	}
	if dp.isAllowedMessage("user-2", "", "dm-1") {
		t.Fatalf("expected DM to still enforce user allowlist")
	}
}

func TestPrepareIncomingMessage(t *testing.T) {
	dp := NewDiscordPlugin(nil, nil)
	dp.setBotUserID("999")
	dp.applyConfig(discordConfig{})

	base := func() *discordgo.Message {
		return &discordgo.Message{
			ChannelID: "chan-1",
			Content:   "hello",
			Author:    &discordgo.User{ID: "user-1"},
		}
	}

	t.Run("dm accepted without mention", func(t *testing.T) {
		msg, ok := dp.prepareIncomingMessage(base())
		if !ok || msg.ChannelID != "chan-1" || msg.Content != "hello" {
			t.Fatalf("expected DM message accepted, got %+v ok=%v", msg, ok)
		}
	})

	t.Run("guild message requires mention", func(t *testing.T) {
		m := base()
		m.GuildID = "guild-1"
		if _, ok := dp.prepareIncomingMessage(m); ok {
			t.Fatalf("expected guild message without mention to be ignored")
		}
	})

	t.Run("guild mention stripped", func(t *testing.T) {
		m := base()
		m.GuildID = "guild-1"
		m.Content = "<@999> hello"
		msg, ok := dp.prepareIncomingMessage(m)
		if !ok || msg.Content != "hello" {
			t.Fatalf("expected mention to be stripped, got %+v ok=%v", msg, ok)
		}
	})

	t.Run("guild nickname mention stripped", func(t *testing.T) {
		m := base()
		m.GuildID = "guild-1"
		m.Content = "<@!999> hello"
		msg, ok := dp.prepareIncomingMessage(m)
		if !ok || msg.Content != "hello" {
			t.Fatalf("expected mention to be stripped, got %+v ok=%v", msg, ok)
		}
	})

	t.Run("guild mentions array counts", func(t *testing.T) {
		m := base()
		m.GuildID = "guild-1"
		m.Mentions = []*discordgo.User{{ID: "999"}}
		if _, ok := dp.prepareIncomingMessage(m); !ok {
			t.Fatalf("expected message mentioning bot via mentions list to be accepted")
		}
	})

	t.Run("guild reply to bot accepted", func(t *testing.T) {
		m := base()
		m.GuildID = "guild-1"
		m.ReferencedMessage = &discordgo.Message{Author: &discordgo.User{ID: "999"}}
		if _, ok := dp.prepareIncomingMessage(m); !ok {
			t.Fatalf("expected reply to bot to be accepted")
		}
	})

	t.Run("guild reply to other rejected", func(t *testing.T) {
		m := base()
		m.GuildID = "guild-1"
		m.ReferencedMessage = &discordgo.Message{Author: &discordgo.User{ID: "other"}}
		if _, ok := dp.prepareIncomingMessage(m); ok {
			t.Fatalf("expected reply to another user to be ignored without mention")
		}
	})

	t.Run("mention only message ignored", func(t *testing.T) {
		m := base()
		m.GuildID = "guild-1"
		m.Content = "<@999>"
		if _, ok := dp.prepareIncomingMessage(m); ok {
			t.Fatalf("expected empty content after stripping mention to be ignored")
		}
	})

	t.Run("bot and webhook messages ignored", func(t *testing.T) {
		m := base()
		m.Author.Bot = true
		if _, ok := dp.prepareIncomingMessage(m); ok {
			t.Fatalf("expected bot message to be ignored")
		}
		m = base()
		m.WebhookID = "wh-1"
		if _, ok := dp.prepareIncomingMessage(m); ok {
			t.Fatalf("expected webhook message to be ignored")
		}
		m = base()
		m.Author.ID = "999"
		if _, ok := dp.prepareIncomingMessage(m); ok {
			t.Fatalf("expected self message to be ignored")
		}
	})

	t.Run("system message ignored", func(t *testing.T) {
		m := base()
		m.Type = discordgo.MessageType(99)
		if _, ok := dp.prepareIncomingMessage(m); ok {
			t.Fatalf("expected system message to be ignored")
		}
	})

	t.Run("mention optional when disabled", func(t *testing.T) {
		requireMention := false
		dp.applyConfig(discordConfig{RequireMentionInGuild: &requireMention})
		m := base()
		m.GuildID = "guild-1"
		if _, ok := dp.prepareIncomingMessage(m); !ok {
			t.Fatalf("expected guild message to be accepted when mention is not required")
		}
		dp.applyConfig(discordConfig{})
	})

	t.Run("disabled gateway ignores messages", func(t *testing.T) {
		disabled := false
		dp.applyConfig(discordConfig{Enabled: &disabled})
		if _, ok := dp.prepareIncomingMessage(base()); ok {
			t.Fatalf("expected messages to be ignored when disabled")
		}
		dp.applyConfig(discordConfig{})
	})
}
