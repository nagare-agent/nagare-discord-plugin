package main

import (
	"time"
)

const idleTimeout = 2 * time.Hour

func (dp *DiscordPlugin) hasChannel(channelID string) bool {
	dp.mu.Lock()
	defer dp.mu.Unlock()

	_, ok := dp.channels[channelID]
	return ok
}

func (dp *DiscordPlugin) setChannel(channelID string) {
	dp.mu.Lock()
	defer dp.mu.Unlock()

	dp.channels[channelID] = struct{}{}
}

func (dp *DiscordPlugin) clearChannel(channelID string) {
	dp.mu.Lock()
	defer dp.mu.Unlock()

	delete(dp.channels, channelID)
}

func (dp *DiscordPlugin) releaseChannel(channelID string) {
	dp.mu.Lock()
	defer dp.mu.Unlock()

	if _, active := dp.channels[channelID]; !active {
		return
	}

	delete(dp.channels, channelID)
	delete(dp.idleTimers, channelID)
	delete(dp.queues, channelID)
	delete(dp.isProcessing, channelID)
	for requestID, approval := range dp.approvals {
		if approval.channelID == channelID {
			delete(dp.approvals, requestID)
		}
	}
	dp.logger().Info("release chat channel due to 2 hours of inactivity.", "channelID", channelID)
}

func (dp *DiscordPlugin) resetIdleTimer(channelID string) {
	if t, ok := dp.idleTimers[channelID]; ok {
		t.Stop()
	}
	dp.idleTimers[channelID] = time.AfterFunc(idleTimeout, func() {
		dp.releaseChannel(channelID)
	})
}

func (dp *DiscordPlugin) finishProcessing(channelID string) {
	dp.mu.Lock()
	dp.isProcessing[channelID] = false
	dp.mu.Unlock()

	dp.clearBuffer(channelID)
}

func (dp *DiscordPlugin) setPendingApproval(requestID, channelID, messageID, prompt string) {
	dp.mu.Lock()
	defer dp.mu.Unlock()
	if dp.approvals == nil {
		dp.approvals = make(map[string]pendingToolApproval)
	}
	dp.approvals[requestID] = pendingToolApproval{
		channelID: channelID,
		messageID: messageID,
		prompt:    prompt,
	}
}

func (dp *DiscordPlugin) getPendingApproval(requestID, channelID string) (pendingToolApproval, bool) {
	dp.mu.Lock()
	defer dp.mu.Unlock()
	approval, ok := dp.approvals[requestID]
	return approval, ok && approval.channelID == channelID
}

func (dp *DiscordPlugin) clearPendingApproval(requestID string) {
	dp.mu.Lock()
	defer dp.mu.Unlock()
	delete(dp.approvals, requestID)
}
