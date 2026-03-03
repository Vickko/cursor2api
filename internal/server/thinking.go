package server

// thinkingWrapper encapsulates the state machine for wrapping thinking content
// with <thinking>...</thinking> tags across streamed frames.
type thinkingWrapper struct {
	opened bool
	closed bool
}

// Wrap processes a frame's thinking and text content, inserting opening/closing
// thinking tags as needed. Returns the combined content string.
func (tw *thinkingWrapper) Wrap(thinking, text string) string {
	var content string
	if !tw.opened && thinking != "" {
		content += "<thinking>\n"
		tw.opened = true
	}
	content += thinking
	if !tw.closed && thinking == "" && text != "" && tw.opened {
		content += "\n</thinking>\n"
		tw.closed = true
	}
	content += text
	return content
}
