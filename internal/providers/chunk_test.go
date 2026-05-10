package providers

import (
	"testing"
	"unicode/utf8"
)

func TestChunkTextSplitsLongText(t *testing.T) {
	chunks := chunkText("hello world again", 7)
	if len(chunks) != 3 {
		t.Fatalf("len(chunks) = %d, want 3: %#v", len(chunks), chunks)
	}
	if chunks[0] != "hello" || chunks[1] != "world" || chunks[2] != "again" {
		t.Fatalf("unexpected chunks: %#v", chunks)
	}
}

func TestChunkTextKeepsShortText(t *testing.T) {
	chunks := chunkText("hello", 10)
	if len(chunks) != 1 || chunks[0] != "hello" {
		t.Fatalf("unexpected chunks: %#v", chunks)
	}
}

func TestChunkTextKeepsUTF8Valid(t *testing.T) {
	chunks := chunkText("hi 你好世界", 4)
	if len(chunks) != 2 {
		t.Fatalf("len(chunks) = %d, want 2: %#v", len(chunks), chunks)
	}
	if chunks[0] != "hi" || chunks[1] != "你好世界" {
		t.Fatalf("unexpected chunks: %#v", chunks)
	}
	for _, chunk := range chunks {
		if !utf8.ValidString(chunk) {
			t.Fatalf("invalid UTF-8 chunk in %#v", chunks)
		}
	}
}
