package main

import (
	"context"
	"strings"
	"testing"
)

func TestSplitMessage(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		limit    int
		expected []string
	}{
		{
			name:     "empty",
			text:     "",
			limit:    10,
			expected: nil,
		},
		{
			name:     "fits in one message",
			text:     "hello",
			limit:    10,
			expected: []string{"hello"},
		},
		{
			name:     "exact limit",
			text:     "0123456789",
			limit:    10,
			expected: []string{"0123456789"},
		},
		{
			name:     "hard split",
			text:     "abcdefghij",
			limit:    4,
			expected: []string{"abcd", "efgh", "ij"},
		},
		{
			name:     "prefers line breaks",
			text:     "hello\nworld\nagain",
			limit:    10,
			expected: []string{"hello\n", "world\n", "again"},
		},
		{
			name:     "prefers spaces",
			text:     "hello world again",
			limit:    10,
			expected: []string{"hello ", "world ", "again"},
		},
		{
			name:     "keeps surrogate pairs intact",
			text:     "𠮷𠮷𠮷",
			limit:    4,
			expected: []string{"𠮷𠮷", "𠮷"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := splitMessage(tt.text, tt.limit)
			if len(got) != len(tt.expected) {
				t.Fatalf("expected %d chunks, got %d: %q", len(tt.expected), len(got), got)
			}

			for i := range got {
				if got[i] != tt.expected[i] {
					t.Errorf("chunk %d: expected %q, got %q", i, tt.expected[i], got[i])
				}
				if tt.limit > 0 && utf16Length(got[i]) > tt.limit {
					t.Errorf("chunk %d exceeds limit: %d > %d", i, utf16Length(got[i]), tt.limit)
				}
			}

			if strings.Join(got, "") != tt.text {
				t.Errorf("chunks do not preserve the original text: %q", got)
			}
		})
	}
}

func TestSendTextMessage_SplitsLongMessages(t *testing.T) {
	dp, api := newTestPlugin()
	text := strings.Repeat("a", discordMaxMessageLength+10)

	if err := dp.sendTextMessage(context.Background(), "chan-1", text); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(api.sent) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(api.sent))
	}

	var joined strings.Builder
	for i, sent := range api.sent {
		joined.WriteString(sent.Content)
		if utf16Length(sent.Content) > discordMaxMessageLength {
			t.Errorf("message %d exceeds the Discord limit: %d", i, utf16Length(sent.Content))
		}
		if sent.AllowedMentions == nil || len(sent.AllowedMentions.Parse) != 0 {
			t.Errorf("message %d should suppress all mentions", i)
		}
	}
	if joined.String() != text {
		t.Errorf("sent messages do not preserve the original text")
	}
}

func TestTruncateUTF16(t *testing.T) {
	if got := truncateUTF16("hello", 10); got != "hello" {
		t.Fatalf("expected unchanged text, got %q", got)
	}
	if got := truncateUTF16("hello world", 5); got != "hello" {
		t.Fatalf("expected %q, got %q", "hello", got)
	}
	if got := truncateUTF16("𠮷𠮷𠮷", 5); got != "𠮷𠮷" {
		t.Fatalf("expected %q, got %q", "𠮷𠮷", got)
	}
}
