package session

import "sync"

type historyEntry struct {
	label  string
	before map[string]PhotoState
	after  map[string]PhotoState
}

// History provides unlimited command-based Undo/Redo over per-photo state diffs.
type History struct {
	mu      sync.Mutex
	entries []historyEntry
	cursor  int
}

// NewHistory creates an empty Undo/Redo history.
func NewHistory() *History {
	return &History{}
}

// Record appends a state diff command, truncating any forward Redo branch.
func (h *History) Record(label string, before, after map[string]PhotoState) {
	if len(before) == 0 && len(after) == 0 {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if h.cursor < len(h.entries) {
		h.entries = h.entries[:h.cursor]
	}

	h.entries = append(h.entries, historyEntry{
		label:  label,
		before: cloneStateMap(before),
		after:  cloneStateMap(after),
	})
	h.cursor = len(h.entries)
}

// Undo reverts the most recent recorded command on states and returns its label.
func (h *History) Undo(states map[string]PhotoState) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.cursor <= 0 || len(h.entries) == 0 {
		return "", false
	}

	h.cursor--
	entry := h.entries[h.cursor]
	if states != nil {
		applyDiff(states, entry.after, entry.before)
	}
	return entry.label, true
}

// Redo reapplies the next undone command on states and returns its label.
func (h *History) Redo(states map[string]PhotoState) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.cursor >= len(h.entries) {
		return "", false
	}

	entry := h.entries[h.cursor]
	h.cursor++
	if states != nil {
		applyDiff(states, entry.before, entry.after)
	}
	return entry.label, true
}

// CanUndo reports whether at least one command can be undone.
func (h *History) CanUndo() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cursor > 0
}

// CanRedo reports whether at least one undone command can be redone.
func (h *History) CanRedo() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cursor < len(h.entries)
}

// Clear discards all recorded Undo/Redo history.
func (h *History) Clear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.entries = nil
	h.cursor = 0
}

func cloneStateMap(src map[string]PhotoState) map[string]PhotoState {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]PhotoState, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func applyDiff(states map[string]PhotoState, from, to map[string]PhotoState) {
	for id := range from {
		if _, exists := to[id]; !exists {
			delete(states, id)
		}
	}
	for id, st := range to {
		if st == (PhotoState{}) {
			delete(states, id)
		} else {
			states[id] = st
		}
	}
}
