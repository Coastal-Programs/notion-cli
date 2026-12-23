package commands

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	clierrors "github.com/Coastal-Programs/notion-cli/v6/internal/errors"
	"github.com/spf13/cobra"
)

func testCustomEmojiServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, func()) {
	t.Helper()
	srv := httptest.NewServer(handler)

	origToken := os.Getenv("NOTION_TOKEN")
	origBase := os.Getenv("NOTION_CLI_BASE_URL")
	_ = os.Setenv("NOTION_TOKEN", "secret_test_token")
	_ = os.Setenv("NOTION_CLI_BASE_URL", srv.URL)

	return srv, func() {
		srv.Close()
		if origToken == "" {
			_ = os.Unsetenv("NOTION_TOKEN")
		} else {
			_ = os.Setenv("NOTION_TOKEN", origToken)
		}
		if origBase == "" {
			_ = os.Unsetenv("NOTION_CLI_BASE_URL")
		} else {
			_ = os.Setenv("NOTION_CLI_BASE_URL", origBase)
		}
	}
}

func runCustomEmojiRoot(t *testing.T, args ...string) (*cobra.Command, *bytes.Buffer, error) {
	t.Helper()
	root := &cobra.Command{Use: "notion-cli", SilenceErrors: true, SilenceUsage: true}
	RegisterCustomEmojiCommands(root)

	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs(args)
	err := root.Execute()
	return root, &buf, err
}

func TestCustomEmojiRetrieve_RequiresID(t *testing.T) {
	_, _, err := runCustomEmojiRoot(t, "custom-emoji", "retrieve")
	if err == nil {
		t.Fatal("expected error when no ID is provided")
	}
}

func TestCustomEmojiSubcommands_Registered(t *testing.T) {
	root := &cobra.Command{Use: "notion-cli"}
	RegisterCustomEmojiCommands(root)
	for _, sub := range []string{"list", "retrieve"} {
		c, _, err := root.Find([]string{"custom-emoji", sub})
		if err != nil || c == nil || c.Name() != sub {
			t.Errorf("subcommand %q not found: %v", sub, err)
		}
	}
}

func TestCustomEmojiList_AcceptsPaginationFlags(t *testing.T) {
	root := &cobra.Command{Use: "notion-cli"}
	RegisterCustomEmojiCommands(root)
	c, _, err := root.Find([]string{"custom-emoji", "list"})
	if err != nil || c == nil {
		t.Fatalf("list subcommand not found: %v", err)
	}
	if c.Flags().Lookup("page-size") == nil {
		t.Error("expected --page-size flag")
	}
	if c.Flags().Lookup("start-cursor") == nil {
		t.Error("expected --start-cursor flag")
	}
}

func TestCustomEmojiList_AllFlagRegistered(t *testing.T) {
	root := &cobra.Command{Use: "notion-cli"}
	RegisterCustomEmojiCommands(root)
	c, _, err := root.Find([]string{"custom-emoji", "list"})
	if err != nil || c == nil {
		t.Fatalf("list subcommand not found: %v", err)
	}
	if c.Flags().Lookup("all") == nil {
		t.Error("expected --all flag")
	}
}

func TestCustomEmojiList_Success(t *testing.T) {
	_, cleanup := testCustomEmojiServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/custom_emojis" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"results":[{"id":"emoji-1","name":"party"}],"has_more":false}`))
	})
	defer cleanup()

	_, _, err := runCustomEmojiRoot(t, "custom-emoji", "list")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// testEmojiList serves the list route only; anything else is rejected, as Notion does.
func testEmojiList(t *testing.T, pages map[string]string) (*[]string, func()) {
	t.Helper()
	var requests []string
	_, cleanup := testCustomEmojiServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		page, ok := pages[r.URL.Query().Get("start_cursor")]
		if r.URL.Path != "/custom_emojis" || !ok {
			w.WriteHeader(http.StatusBadRequest)
			page = `{"status":400,"code":"invalid_request_url","message":"Invalid request URL."}`
		}
		_, _ = w.Write([]byte(page))
	})
	return &requests, cleanup
}

func TestCustomEmojiRetrieve_Success(t *testing.T) {
	requests, cleanup := testEmojiList(t, map[string]string{
		"":   `{"results":[{"id":"00000000-0000-0000-0000-000000000001","name":"one","url":"u1"}],"has_more":true,"next_cursor":"c2"}`,
		"c2": `{"results":[{"id":"00000000-0000-0000-0000-000000000002","name":"two","url":"u2"}],"has_more":true,"next_cursor":"c3"}`,
	})
	defer cleanup()

	out, stderr, err := runCaptured(t, RegisterCustomEmojiCommands,
		"custom-emoji", "retrieve", "00000000000000000000000000000002", "--json")
	if err != nil {
		t.Fatalf("unexpected error: %v (%s)", err, stderr)
	}

	data := envelopeData(t, out)
	if data["name"] != "two" || data["url"] != "u2" || data["id"] != "00000000-0000-0000-0000-000000000002" {
		t.Errorf("data = %v", data)
	}
	want := []string{"/custom_emojis?page_size=100", "/custom_emojis?page_size=100&start_cursor=c2"}
	if !reflect.DeepEqual(*requests, want) {
		t.Errorf("requests = %v, want %v (stop at the first match)", *requests, want)
	}
}

func TestCustomEmojiRetrieve_NotFound(t *testing.T) {
	_, cleanup := testEmojiList(t, map[string]string{
		"": `{"results":[{"id":"00000000-0000-0000-0000-000000000001","name":"one","url":"u1"}],"has_more":false}`,
	})
	defer cleanup()

	_, _, err := runCaptured(t, RegisterCustomEmojiCommands,
		"custom-emoji", "retrieve", "00000000000000000000000000000002", "--json")

	var cliErr *clierrors.NotionCLIError
	if !errors.As(err, &cliErr) || cliErr.Code != clierrors.CodeNotFound || cliErr.ExitCode() != clierrors.ExitAPIError {
		t.Errorf("err = %v, want NOT_FOUND with exit 1", err)
	}
}

func TestCustomEmojiList_All(t *testing.T) {
	callCount := 0
	_, cleanup := testCustomEmojiServer(t, func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.Header().Set("Content-Type", "application/json")
		if callCount == 1 {
			_, _ = w.Write([]byte(`{"results":[{"id":"e1","name":"party","url":"https://example.com"}],"has_more":true,"next_cursor":"c1"}`))
		} else {
			_, _ = w.Write([]byte(`{"results":[{"id":"e2","name":"tada","url":"https://example.com"}],"has_more":false}`))
		}
	})
	defer cleanup()

	_, _, err := runCustomEmojiRoot(t, "custom-emoji", "list", "--all")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if callCount < 2 {
		t.Errorf("expected at least 2 calls for --all pagination, got %d", callCount)
	}
}
