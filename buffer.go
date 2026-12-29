package main

import (
	"strings"
	"sync"
)

// MessageBuffer stores accumulated text chunks for a channel thread-safely.
type MessageBuffer struct {
	mu     sync.Mutex
	buffer strings.Builder
}

func (mb *MessageBuffer) Append(text string) {
	mb.mu.Lock()
	defer mb.mu.Unlock()
	mb.buffer.WriteString(text)
}

func (mb *MessageBuffer) String() string {
	mb.mu.Lock()
	defer mb.mu.Unlock()
	return mb.buffer.String()
}

func (dp *DiscordPlugin) getOrCreateBuffer(channelID string) *MessageBuffer {
	val, _ := dp.messageBuffers.LoadOrStore(channelID, &MessageBuffer{})
	return val.(*MessageBuffer)
}

func (dp *DiscordPlugin) clearBuffer(channelID string) {
	dp.messageBuffers.Delete(channelID)
}
