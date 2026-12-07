package mcpserver

const (
	defaultReadLimit   = 50
	maxReadLimit       = 500
	defaultSearchLimit = 20
	maxSearchLimit     = 100

	minChatRefChars = 1
	maxChatRefChars = 200
	minQueryChars   = 2
	maxQueryChars   = 200
	maxCursorChars  = 512

	// maxResponseChars caps the text block of one tool result.
	maxResponseChars = 50_000
	// headerBudget is room kept for the header lines when sizing a page.
	headerBudget = 700
	// storeChunk is how many rows one store call may return.
	storeChunk = 200
)
