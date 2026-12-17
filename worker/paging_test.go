package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testClient(t *testing.T, h http.HandlerFunc) (*Client, string) {
	srv := httptest.NewServer(h)
	old := api
	api = srv.URL
	t.Cleanup(func() { srv.Close(); api = old })
	return NewClient("t"), srv.URL
}

// searchServer has `pages` pages of review requests and one page of everything else.
func searchServer(t *testing.T, pages int, fail string) *Client {
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Variables map[string]string }
		json.NewDecoder(r.Body).Decode(&in)
		page := func(n int) string {
			return fmt.Sprintf(`{"nodes":[{"url":"u%d","title":"t","repository":{"nameWithOwner":"a/b"}}],"pageInfo":{"hasNextPage":%t,"endCursor":"%d"}}`, n, n < pages, n)
		}
		if after := in.Variables["after"]; after != "" {
			if after == fail {
				w.WriteHeader(502)
				return
			}
			var n int
			fmt.Sscan(after, &n)
			fmt.Fprintf(w, `{"data":{"search":%s}}`, page(n+1))
			return
		}
		empty := `{"nodes":[],"pageInfo":{"hasNextPage":false}}`
		fmt.Fprintf(w, `{"data":{"review":%s,"assigned":%s,"mentioned":%s,"authored":%s}}`, page(1), empty, empty, empty)
	})
	return c
}

func TestSearchReadsEveryPage(t *testing.T) {
	tasks, _, limited, err := searchServer(t, 3, "").search(context.Background())
	if err != nil || limited || len(tasks) != 3 || tasks[2].URL != "u3" || tasks[2].Source != "review" {
		t.Fatal(tasks, limited, err)
	}
}

func TestSearchStopsAtTheCapAndSaysSo(t *testing.T) {
	tasks, _, limited, err := searchServer(t, 99, "").search(context.Background())
	if err != nil || !limited || len(tasks) != maxSearchPages {
		t.Fatal(len(tasks), limited, err)
	}
}

func TestSearchFailsWholeWhenAPageFails(t *testing.T) {
	if tasks, _, _, err := searchServer(t, 3, "1").search(context.Background()); err == nil || tasks != nil {
		t.Fatal("a partial list must not replace the previous one", tasks, err)
	}
}

func TestNotificationsFollowPagesAndRetryAfterAFailure(t *testing.T) {
	broken := true
	var base string
	c, base := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			if broken {
				w.WriteHeader(502)
				return
			}
			io.WriteString(w, `[{"subject":{"title":"two"}}]`)
			return
		}
		if r.Header.Get("If-Modified-Since") != "" {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("Last-Modified", "Thu, 17 Dec 2026 00:00:00 GMT")
		w.Header().Set("Link", fmt.Sprintf(`<%s/notifications?per_page=50&page=2>; rel="next"`, base))
		io.WriteString(w, `[{"subject":{"title":"one"}}]`)
	})
	if err := c.notifications(context.Background()); err == nil || c.lastModified != "" {
		t.Fatal("a failed page must be fetched again", err)
	}
	broken = false
	for range 2 { // the second round is a 304 and keeps the list
		if err := c.notifications(context.Background()); err != nil || len(c.notes) != 2 {
			t.Fatal(c.notes, err)
		}
	}
}

func TestNextPageStaysOnTheAPI(t *testing.T) {
	if got := nextPage(`<https://evil.test/x>; rel="next"`); got != "" {
		t.Error("the token must not be sent to", got)
	}
	link := `<` + api + `/a?page=1>; rel="prev", <` + api + `/a?page=3>; rel="next"`
	if got := nextPage(link); !strings.HasSuffix(got, "page=3") {
		t.Error(got)
	}
}
