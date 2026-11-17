package session

import (
	"reflect"
	"testing"
)

func TestSentenceChunker(t *testing.T) {
	var c sentenceChunker
	var got []string
	for _, d := range []string{"Sure, I can", " help. Your meeting is at 3", ".30 tomorrow! Want me to", " move it?"} {
		got = append(got, c.Push(d)...)
	}
	want := []string{"Sure, I can help.", " Your meeting is at 3.30 tomorrow!"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if rest := c.Flush(); rest != " Want me to move it?" {
		t.Fatalf("flush got %q", rest)
	}
}

func TestJoinText(t *testing.T) {
	if got := joinText(" book a table ", "for two at seven"); got != "book a table for two at seven" {
		t.Fatalf("got %q", got)
	}
	if got := joinText("", "hi"); got != "hi" {
		t.Fatalf("got %q", got)
	}
}
