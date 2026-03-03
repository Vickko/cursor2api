package server

import "testing"

func TestThinkingWrapper_NoThinking(t *testing.T) {
	tw := &thinkingWrapper{}
	got := tw.Wrap("", "hello")
	if got != "hello" {
		t.Errorf("expected 'hello', got %q", got)
	}
	if tw.opened {
		t.Error("should not have opened thinking tag")
	}
}

func TestThinkingWrapper_ThinkingOnly(t *testing.T) {
	tw := &thinkingWrapper{}
	got := tw.Wrap("reasoning...", "")
	if got != "<thinking>\nreasoning..." {
		t.Errorf("expected opening tag + thinking, got %q", got)
	}
	if !tw.opened {
		t.Error("should have opened thinking tag")
	}
	if tw.closed {
		t.Error("should not have closed thinking tag yet")
	}
}

func TestThinkingWrapper_ThinkingThenText(t *testing.T) {
	tw := &thinkingWrapper{}

	// First frame: thinking
	got1 := tw.Wrap("step1", "")
	if got1 != "<thinking>\nstep1" {
		t.Errorf("frame 1: got %q", got1)
	}

	// Second frame: more thinking
	got2 := tw.Wrap("step2", "")
	if got2 != "step2" {
		t.Errorf("frame 2: got %q", got2)
	}

	// Third frame: transition to text
	got3 := tw.Wrap("", "answer")
	if got3 != "\n</thinking>\nanswer" {
		t.Errorf("frame 3: got %q", got3)
	}
	if !tw.closed {
		t.Error("should have closed thinking tag")
	}
}

func TestThinkingWrapper_TextOnly(t *testing.T) {
	tw := &thinkingWrapper{}

	got1 := tw.Wrap("", "part1")
	if got1 != "part1" {
		t.Errorf("frame 1: got %q", got1)
	}

	got2 := tw.Wrap("", "part2")
	if got2 != "part2" {
		t.Errorf("frame 2: got %q", got2)
	}

	if tw.opened || tw.closed {
		t.Error("should never have opened/closed thinking tags")
	}
}

func TestThinkingWrapper_AlreadyClosed(t *testing.T) {
	tw := &thinkingWrapper{}

	tw.Wrap("think", "")
	tw.Wrap("", "text1")

	// After closing, subsequent text should pass through
	got := tw.Wrap("", "text2")
	if got != "text2" {
		t.Errorf("after close: got %q", got)
	}
}

func TestThinkingWrapper_EmptyFrame(t *testing.T) {
	tw := &thinkingWrapper{}
	got := tw.Wrap("", "")
	if got != "" {
		t.Errorf("empty frame: got %q", got)
	}
}
