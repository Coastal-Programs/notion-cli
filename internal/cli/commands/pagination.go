package commands

import (
	"fmt"
	"io"

	"github.com/Coastal-Programs/notion-cli/v6/pkg/output"
)

// pageStatus tracks whether a paginated fetch returned everything. Results can
// be short because more pages remain, or because Notion's query result limit was
// hit, which it reports as request_status on the response pages.
type pageStatus struct {
	hasMore       bool
	nextCursor    any            // string, or nil when there is nowhere to resume from
	requestStatus map[string]any // set once any page reports "incomplete"
}

// add records one response page.
func (s *pageStatus) add(page map[string]any) {
	s.hasMore, _ = page["has_more"].(bool)
	s.nextCursor = page["next_cursor"]
	if status, _ := page["request_status"].(map[string]any); status["type"] == "incomplete" {
		s.requestStatus = status
	}
}

// cursor returns the cursor for the following page, or "" after the last one.
func (s *pageStatus) cursor() string {
	if !s.hasMore {
		return ""
	}
	cursor, _ := s.nextCursor.(string)
	return cursor
}

// report adds the pagination fields to data, for JSON formats only.
func (s *pageStatus) report(data map[string]any, format output.Format) {
	if !isJSONFormat(format) {
		return
	}
	data["has_more"] = s.hasMore
	data["next_cursor"] = s.nextCursor
	if s.requestStatus != nil {
		data["request_status"] = s.requestStatus
	}
}

// warnIncomplete says on w that Notion itself cut the results short.
func (s *pageStatus) warnIncomplete(w io.Writer) {
	if s.requestStatus != nil {
		_, _ = fmt.Fprintf(w, "Warning: Notion returned incomplete results (%v); narrow the filter to reach the rest\n",
			s.requestStatus["incomplete_reason"])
	}
}

// warnPageLimit says on w that the CLI itself stopped paginating.
func warnPageLimit(w io.Writer) {
	_, _ = fmt.Fprintf(w, "Warning: reached maximum pagination limit (%d pages)\n", maxPaginationPages)
}
