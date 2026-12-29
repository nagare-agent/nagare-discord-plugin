package main

import "testing"

func TestDiscordChannelManagement(t *testing.T) {
	dp := NewDiscordPlugin(nil, nil)

	if dp.hasChannel("chan-1") {
		t.Fatalf("expected channel not to exist")
	}

	dp.setChannel("chan-1")
	if !dp.hasChannel("chan-1") {
		t.Fatalf("expected channel to exist after setChannel")
	}

	dp.clearChannel("chan-1")
	if dp.hasChannel("chan-1") {
		t.Fatalf("expected channel not to exist after clearChannel")
	}

	dp.setChannel("chan-1")
	dp.setPendingApproval("req-1", "chan-1", "msg-1", "Run command?")
	if _, ok := dp.getPendingApproval("req-1", "chan-1"); !ok {
		t.Fatalf("expected pending approval for channel")
	}
	if _, ok := dp.getPendingApproval("req-1", "other"); ok {
		t.Fatalf("expected pending approval to be scoped to its channel")
	}

	dp.releaseChannel("chan-1")
	if dp.hasChannel("chan-1") {
		t.Fatalf("expected channel to be released")
	}
	if _, ok := dp.getPendingApproval("req-1", "chan-1"); ok {
		t.Fatalf("expected pending approvals to be cleared on release")
	}

	dp.isProcessing["chan-1"] = true
	dp.getOrCreateBuffer("chan-1").Append("partial")
	dp.finishProcessing("chan-1")
	dp.mu.Lock()
	processing := dp.isProcessing["chan-1"]
	dp.mu.Unlock()
	if processing {
		t.Fatalf("expected isProcessing=false after finishProcessing")
	}
	if dp.getOrCreateBuffer("chan-1").String() != "" {
		t.Fatalf("expected buffer to be cleared after finishProcessing")
	}
}
