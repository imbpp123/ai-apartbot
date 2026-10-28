package service

import "encoding/json"

type ToolCall struct {
	ID, Name  string
	Arguments json.RawMessage
}

type ModelReply struct {
	Text   string
	Calls  []ToolCall
	Output []json.RawMessage
}

// ModelExchange keeps opaque model output with application tool results for one round.
type ModelExchange struct {
	Output  []json.RawMessage
	Results []ToolOutput
}

type ToolOutput struct {
	CallID string
	Result ToolResult
}
