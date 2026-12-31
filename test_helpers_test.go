package main

import (
	"sync"

	"github.com/bwmarrin/discordgo"
)

type fakeDiscordAPI struct {
	mu            sync.Mutex
	sent          []*discordgo.MessageSend
	edits         []*discordgo.MessageEdit
	responses     []*discordgo.InteractionResponse
	followups     []*discordgo.WebhookParams
	commands      []*discordgo.ApplicationCommand
	nextMessageID string
	channel       *discordgo.Channel
	guild         *discordgo.Guild
	guildErr      error
	err           error
}

func (f *fakeDiscordAPI) Channel(channelID string, _ ...discordgo.RequestOption) (*discordgo.Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	if f.channel != nil {
		return f.channel, nil
	}
	return &discordgo.Channel{ID: channelID}, nil
}

func (f *fakeDiscordAPI) Guild(guildID string, _ ...discordgo.RequestOption) (*discordgo.Guild, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.guildErr != nil {
		return nil, f.guildErr
	}
	if f.err != nil {
		return nil, f.err
	}
	if f.guild != nil {
		return f.guild, nil
	}
	return &discordgo.Guild{ID: guildID}, nil
}

func (f *fakeDiscordAPI) ChannelMessageSendComplex(channelID string, data *discordgo.MessageSend, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	f.sent = append(f.sent, data)
	id := f.nextMessageID
	if id == "" {
		id = "sent-1"
	}
	return &discordgo.Message{ID: id, ChannelID: channelID}, nil
}

func (f *fakeDiscordAPI) ChannelMessageEditComplex(m *discordgo.MessageEdit, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	f.edits = append(f.edits, m)
	return &discordgo.Message{ID: m.ID, ChannelID: m.Channel}, nil
}

func (f *fakeDiscordAPI) InteractionRespond(interaction *discordgo.Interaction, resp *discordgo.InteractionResponse, _ ...discordgo.RequestOption) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.responses = append(f.responses, resp)
	return nil
}

func (f *fakeDiscordAPI) FollowupMessageCreate(interaction *discordgo.Interaction, wait bool, data *discordgo.WebhookParams, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	f.followups = append(f.followups, data)
	return &discordgo.Message{ID: "followup-1"}, nil
}

func (f *fakeDiscordAPI) ApplicationCommandBulkOverwrite(appID string, guildID string, commands []*discordgo.ApplicationCommand, _ ...discordgo.RequestOption) ([]*discordgo.ApplicationCommand, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	f.commands = commands
	return commands, nil
}

func newTestPlugin() (*DiscordPlugin, *fakeDiscordAPI) {
	api := &fakeDiscordAPI{}
	dp := NewDiscordPlugin(nil, nil)
	dp.api = api
	return dp, api
}
