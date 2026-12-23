package commands

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"
)

const pagedID = "11111111-1111-1111-1111-111111111111"

// pagedRequest is the pagination input of one request, from the body or query.
type pagedRequest struct{ Size, Cursor string }

func testPagedServer(t *testing.T, respond func(n int, r pagedRequest) map[string]any) (*[]pagedRequest, func()) {
	t.Helper()
	var mu sync.Mutex
	var got []pagedRequest
	_, cleanup := testDBServer(t, func(w http.ResponseWriter, r *http.Request) {
		req := pagedRequest{r.URL.Query().Get("page_size"), r.URL.Query().Get("start_cursor")}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) == nil {
			if size, ok := body["page_size"].(float64); ok {
				req.Size = strconv.Itoa(int(size))
			}
			if cursor, ok := body["start_cursor"].(string); ok {
				req.Cursor = cursor
			}
		}
		mu.Lock()
		got = append(got, req)
		n := len(got)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(respond(n, req))
	})
	return &got, cleanup
}

// listPage is one page of n results; a non-empty cursor means there are more.
func listPage(n int, cursor string) map[string]any {
	results := make([]any, n)
	for i := range results {
		results[i] = map[string]any{"id": strconv.Itoa(i), "parent": map[string]any{"database_id": "db1"}}
	}
	page := map[string]any{"object": "list", "results": results, "has_more": cursor != "", "next_cursor": nil}
	if cursor != "" {
		page["next_cursor"] = cursor
	}
	return page
}

func incomplete(page map[string]any) map[string]any {
	page["request_status"] = map[string]any{"type": "incomplete", "incomplete_reason": "query_result_limit_reached"}
	return page
}

func wantCursor(t *testing.T, data map[string]any, hasMore bool, cursor any) {
	t.Helper()
	next, present := data["next_cursor"]
	if data["has_more"] != hasMore || !present || next != cursor {
		t.Errorf("has_more/next_cursor = %v/%v (present %v), want %v/%v", data["has_more"], next, present, hasMore, cursor)
	}
}

func wantIncomplete(t *testing.T, data map[string]any, stderr string) {
	t.Helper()
	status, _ := data["request_status"].(map[string]any)
	if status["type"] != "incomplete" || status["incomplete_reason"] != "query_result_limit_reached" {
		t.Errorf("request_status = %v", data["request_status"])
	}
	if !strings.Contains(stderr, "incomplete") {
		t.Errorf("stderr = %q, want an incomplete-results warning", stderr)
	}
}

// runJSON runs a command with --json and returns the data object and stderr.
func runJSON(t *testing.T, register func(*cobra.Command), args ...string) (map[string]any, string) {
	t.Helper()
	out, stderr, err := runCaptured(t, register, append(args, "--json")...)
	if err != nil {
		t.Fatalf("%v: %v (%s)", args, err, stderr)
	}
	return envelopeData(t, out), stderr
}

func sizes(got []pagedRequest) []string {
	out := make([]string, len(got))
	for i, r := range got {
		out[i] = r.Size
	}
	return out
}

func dbQuery(extra ...string) []string {
	return append([]string{"db", "query", pagedID, "--data-source", pagedID}, extra...)
}

func TestDBQuery_ReportsCursorInJSONOnly(t *testing.T) {
	_, cleanup := testPagedServer(t, func(int, pagedRequest) map[string]any { return listPage(2, "next") })
	defer cleanup()

	data, stderr := runJSON(t, RegisterDBCommands, dbQuery()...)
	wantCursor(t, data, true, "next")
	if _, ok := data["request_status"]; ok {
		t.Error("complete results must not carry request_status")
	}
	if stderr != "" {
		t.Errorf("an ordinary first page must not warn: %q", stderr)
	}

	for _, format := range []string{"--csv", "--markdown"} {
		out, _, err := runCaptured(t, RegisterDBCommands, dbQuery(format)...)
		if err != nil {
			t.Fatal(err)
		}
		if header, _, _ := strings.Cut(out, "\n"); strings.Contains(header, "has_more") || strings.Contains(header, "cursor") {
			t.Errorf("%s columns changed: %q", format, header)
		}
	}
}

// A later page without the status must not erase it.
func TestDBQuery_ReportsIncompleteFromAnyPage(t *testing.T) {
	_, cleanup := testPagedServer(t, func(n int, _ pagedRequest) map[string]any {
		if n == 1 {
			return incomplete(listPage(1, "c2"))
		}
		return listPage(1, "")
	})
	defer cleanup()

	data, stderr := runJSON(t, RegisterDBCommands, dbQuery("--page-all")...)
	wantIncomplete(t, data, stderr)
	wantCursor(t, data, false, nil)
}

func TestDBQuery_PageLimitReportsCursor(t *testing.T) {
	got, cleanup := testPagedServer(t, func(int, pagedRequest) map[string]any { return listPage(0, "again") })
	defer cleanup()

	data, stderr := runJSON(t, RegisterDBCommands, dbQuery("--page-all")...)
	if len(*got) != maxPaginationPages {
		t.Errorf("requests = %d, want %d", len(*got), maxPaginationPages)
	}
	wantCursor(t, data, true, "again")
	if !strings.Contains(stderr, "maximum pagination limit") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestDBQuery_PageSizes(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{nil, []string{"10"}},
		{[]string{"--page-all"}, []string{"100", "100"}},
		{[]string{"--page-all", "--page-size", "7"}, []string{"7", "7"}},
	} {
		got, cleanup := testPagedServer(t, func(n int, _ pagedRequest) map[string]any {
			if n == 1 {
				return listPage(1, "c2")
			}
			return listPage(1, "")
		})
		runJSON(t, RegisterDBCommands, dbQuery(tc.args...)...)
		cleanup()
		if !reflect.DeepEqual(sizes(*got), tc.want) {
			t.Errorf("%v: page sizes = %v, want %v", tc.args, sizes(*got), tc.want)
		}
	}
}

// fullPages answers with exactly the requested number of rows, forever.
func fullPages(n int, r pagedRequest) map[string]any {
	size, _ := strconv.Atoi(r.Size)
	return listPage(size, "c"+strconv.Itoa(n))
}

func TestSearch_ReportsCursor(t *testing.T) {
	got, cleanup := testPagedServer(t, fullPages)
	defer cleanup()

	data, stderr := runJSON(t, RegisterSearchCommand, "search")
	wantCursor(t, data, true, "c1")
	if !reflect.DeepEqual(sizes(*got), []string{"5"}) || stderr != "" {
		t.Errorf("sizes = %v, stderr = %q", sizes(*got), stderr)
	}
}

// Only the remainder is requested on the last page, so next_cursor is exact.
func TestSearch_LimitAsksForWhatIsLeft(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		want   []string
		cursor string
	}{
		{[]string{"--limit", "150"}, []string{"100", "50"}, "c2"},
		{[]string{"--limit", "15", "--page-size", "10"}, []string{"10", "5"}, "c2"},
		{[]string{"--limit", "3"}, []string{"3"}, "c1"},
	} {
		got, cleanup := testPagedServer(t, fullPages)
		data, _ := runJSON(t, RegisterSearchCommand, append([]string{"search"}, tc.args...)...)
		cleanup()
		if !reflect.DeepEqual(sizes(*got), tc.want) {
			t.Errorf("%v: page sizes = %v, want %v", tc.args, sizes(*got), tc.want)
		}
		if data["result_count"] != float64(mustAtoi(t, tc.args[1])) {
			t.Errorf("%v: result_count = %v", tc.args, data["result_count"])
		}
		wantCursor(t, data, true, tc.cursor)
	}
}

func mustAtoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Cutting a filtered page drops matches that no cursor can resume from.
func TestSearch_FilterCutHasNoCursor(t *testing.T) {
	got, cleanup := testPagedServer(t, func(int, pagedRequest) map[string]any { return listPage(3, "") })
	defer cleanup()

	data, _ := runJSON(t, RegisterSearchCommand, "search", "--database", "db1", "--limit", "2")
	wantCursor(t, data, true, nil)
	if data["result_count"] != float64(2) || !reflect.DeepEqual(sizes(*got), []string{"100"}) {
		t.Errorf("result_count = %v, sizes = %v", data["result_count"], sizes(*got))
	}
}

func TestViewQueryAll_ReportsIncomplete(t *testing.T) {
	_, cleanup := testPagedServer(t, func(int, pagedRequest) map[string]any {
		page := incomplete(listPage(1, ""))
		page["id"] = "q1"
		return page
	})
	defer cleanup()

	data, stderr := runJSON(t, RegisterViewCommands, "view", "query", pagedID, "--all")
	wantIncomplete(t, data, stderr)
}

func TestAPIPaginate_ReportsIncomplete(t *testing.T) {
	_, cleanup := testPagedServer(t, func(n int, _ pagedRequest) map[string]any {
		if n == 1 {
			return incomplete(listPage(1, "c2"))
		}
		return listPage(1, "")
	})
	defer cleanup()

	data, stderr := runJSON(t, RegisterAPICommand, "api", "data_sources/ds/query", "-X", "POST", "--paginate")
	wantIncomplete(t, data, stderr)
	wantCursor(t, data, false, nil)
}

func TestAPIPaginate_PageLimitReportsCursor(t *testing.T) {
	_, cleanup := testPagedServer(t, func(int, pagedRequest) map[string]any { return listPage(0, "again") })
	defer cleanup()

	data, stderr := runJSON(t, RegisterAPICommand, "api", "users", "--paginate")
	wantCursor(t, data, true, "again")
	if !strings.Contains(stderr, "maximum pagination limit") {
		t.Errorf("stderr = %q", stderr)
	}
}
