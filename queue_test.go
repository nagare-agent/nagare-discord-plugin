package main

import (
	"errors"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestDiscordChannelName(t *testing.T) {
	tests := []struct {
		name    string
		channel *discordgo.Channel
		want    string
	}{
		{
			name:    "guild channel name",
			channel: &discordgo.Channel{Name: "general"},
			want:    "general",
		},
		{
			name: "dm recipient global name",
			channel: &discordgo.Channel{
				Recipients: []*discordgo.User{{GlobalName: "Alice Smith", Username: "alice"}},
			},
			want: "Alice Smith",
		},
		{
			name: "dm recipient username fallback",
			channel: &discordgo.Channel{
				Recipients: []*discordgo.User{{Username: "alice"}},
			},
			want: "alice",
		},
		{
			name: "group dm recipients joined",
			channel: &discordgo.Channel{
				Recipients: []*discordgo.User{
					{GlobalName: "Alice"},
					{Username: "bob"},
				},
			},
			want: "Alice, bob",
		},
		{
			name:    "nil channel",
			channel: nil,
			want:    "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := discordChannelName(tt.channel); got != tt.want {
				t.Fatalf("discordChannelName() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDiscordResolveChannelName(t *testing.T) {
	dp, api := newTestPlugin()
	api.channel = &discordgo.Channel{ID: "chan-1", GuildID: "guild-1", Name: "general"}
	api.guild = &discordgo.Guild{ID: "guild-1", Name: "Nagare Server"}

	if got := dp.resolveChannelName("chan-1"); got != "Nagare Server / #general" {
		t.Fatalf("resolveChannelName() = %q, want %q", got, "Nagare Server / #general")
	}

	api.guildErr = errors.New("missing guild permissions")
	if got := dp.resolveChannelName("chan-1"); got != "general" {
		t.Fatalf("resolveChannelName() = %q, want channel name fallback", got)
	}

	api.guildErr = nil
	api.channel = &discordgo.Channel{ID: "dm-1", Recipients: []*discordgo.User{{Username: "alice"}}}
	if got := dp.resolveChannelName("dm-1"); got != "alice" {
		t.Fatalf("resolveChannelName() = %q, want %q", got, "alice")
	}

	api.err = errors.New("missing permissions")
	if got := dp.resolveChannelName("chan-1"); got != "" {
		t.Fatalf("resolveChannelName() = %q, want empty fallback", got)
	}
}
