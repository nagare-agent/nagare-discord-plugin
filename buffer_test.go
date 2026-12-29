package main

import "testing"

func TestMessageBuffer(t *testing.T) {
	mb := &MessageBuffer{}

	mb.Append("Hello ")
	mb.Append("Discord ")
	mb.Append("World")

	expected := "Hello Discord World"
	if mb.String() != expected {
		t.Fatalf("expected buffer content %q, got %q", expected, mb.String())
	}

	dp := NewDiscordPlugin(nil, nil)
	b1 := dp.getOrCreateBuffer("chan-1")
	b2 := dp.getOrCreateBuffer("chan-1")
	if b1 != b2 {
		t.Fatalf("expected identical buffer instance for same channelID")
	}

	dp.clearBuffer("chan-1")
	b3 := dp.getOrCreateBuffer("chan-1")
	if b1 == b3 && b3.String() != "" {
		t.Fatalf("expected fresh buffer after clearBuffer")
	}
}
