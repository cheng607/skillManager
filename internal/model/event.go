package model

// Event is one NDJSON progress line. The CLI writes it to stderr, the desktop
// shell forwards it to the frontend, and the local web shell returns it next to
// the result — so it is a shared contract, not an internal detail.
//
// Keys are omitted when a kind of event does not carry them: a finished
// `result` event has no step/op, a `progress` event has no error. That keeps
// each line small and makes "which fields does this event have" answerable from
// the type instead of from whichever map a caller happened to build.
type Event struct {
	Event  string     `json:"event"` // log | progress | result
	TaskID string     `json:"taskId,omitempty"`
	Msg    string     `json:"msg,omitempty"`
	OK     *bool      `json:"ok,omitempty"`
	Error  *ErrorInfo `json:"error,omitempty"`
	Step   int        `json:"step,omitempty"`
	Total  int        `json:"total,omitempty"`
	Phase  string     `json:"phase,omitempty"`
	Op     string     `json:"op,omitempty"`
}

// EventLogged is the progress line emitted for one human-readable log message.
func EventLogged(taskID, msg string) Event {
	return Event{Event: "log", TaskID: taskID, Msg: msg}
}

// EventResult closes a task. A failed task carries the same ErrorInfo the
// result envelope reports, so a UI can render it without a second lookup.
func EventResult(taskID string, err *ErrorInfo) Event {
	if err != nil {
		ok := false
		return Event{Event: "result", TaskID: taskID, OK: &ok, Error: err}
	}
	ok := true
	return Event{Event: "result", TaskID: taskID, OK: &ok}
}

// EventProgress reports one step of a longer operation.
func EventProgress(taskID, phase, op, msg string, step, total int) Event {
	return Event{
		Event: "progress", TaskID: taskID, Phase: phase, Op: op,
		Msg: msg, Step: step, Total: total,
	}
}
